package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/venabots/autoreview/internal/control"
	"github.com/venabots/autoreview/internal/engine"
	"github.com/venabots/autoreview/internal/gh"
	"github.com/venabots/autoreview/internal/ledger"
	"github.com/venabots/autoreview/internal/repo"
	"github.com/venabots/autoreview/internal/sanitize"
)

// runControl is `autoreview autofix|fix|review|stop|status ...`: it asks the
// runs that are open for this repository, and prints what they answer.
func runControl(args []string, stdout, stderr io.Writer) int {
	opts, err := control.Parse(args)
	if err != nil {
		say(stderr, "error: %s\nsee autoreview %s --help\n", sanitize.Line(err.Error()), args[0])
		return engine.ExitFailed
	}
	if opts.Help {
		say(stdout, "%s", control.Help)
		return engine.ExitOK
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	c, err := findRuns(ctx)
	if err == nil && opts.Requests[0].Do == control.Report {
		err = c.status(ctx, opts.JSON, stdout)
	}
	if err != nil {
		say(stderr, "error: %s\n", sanitize.Line(err.Error()))
		return engine.ExitFailed
	}
	code := engine.ExitOK
	for _, request := range opts.Requests {
		if request.Do != control.Report {
			code = max(code, c.command(ctx, request, stdout, stderr))
		}
	}
	return code
}

// controller is one repository and the sockets of the runs open for it.
type controller struct {
	repo repo.Context
	runs []string
}

func findRuns(ctx context.Context) (controller, error) {
	rc, err := repo.Load(ctx, gh.Exec, git)
	if err != nil {
		return controller{}, err
	}
	dir, ok := ledger.StateDir(os.Getenv)
	if !ok {
		return controller{}, errNoStateDir
	}
	runs, err := control.Runs(dir, rc.Slug())
	return controller{repo: rc, runs: runs}, err
}

// command carries out one request and says how it went.
func (c controller) command(ctx context.Context, request control.Request, stdout, stderr io.Writer) int {
	saved, err := c.remember(request)
	if err != nil {
		say(stderr, "error: could not save autofix for PR #%d: %s\n", request.PR, sanitize.Line(err.Error()))
		return engine.ExitFailed
	}
	got := c.ask(ctx, request)
	switch {
	case !got.reached && saved:
		say(stdout, "%s\n", c.savedOnly(request))
		return engine.ExitOK
	case !got.reached:
		say(stderr, "error: no autoreview is open for %s\n", c.repo.Slug())
		return engine.ExitFailed
	}
	for _, note := range got.did {
		say(stdout, "%s\n", sanitize.Line(note))
	}
	if got.done && !got.failed {
		return engine.ExitOK
	}
	for _, note := range got.refused {
		say(stderr, "error: %s\n", sanitize.Line(note))
	}
	return engine.ExitFailed
}

// outcome is what the open runs made of one request between them.
type outcome struct {
	// reached says a run was there to ask, and done that one did it. failed
	// says one could not be asked, so it may not know.
	reached, done, failed bool
	did, refused          []string
}

// ask sends a request to the open runs. A fix or a review is asked of one
// run at a time until one takes it: two views of a repository would
// otherwise both start it. Autofix and stop go to every run.
func (c controller) ask(ctx context.Context, request control.Request) outcome {
	once := request.Do == control.Fix || request.Do == control.Review
	var got outcome
	for _, run := range c.runs {
		reply, err := control.Send(ctx, run, request)
		if errors.Is(err, control.ErrGone) {
			continue
		}
		got.reached = true
		switch {
		case err != nil:
			got.failed = true
			got.refused = append(got.refused, "could not reach an open autoreview: "+err.Error())
		case reply.Done:
			got.done = true
			got.did = append(got.did, reply.Notes...)
		default:
			got.refused = append(got.refused, reply.Notes...)
		}
		if got.done && once {
			break
		}
	}
	return got
}

// remember writes down autofix for one PR before any run is asked. A view
// that opens between the two reads it, so the PR is never taken over in the
// gap, and with no view open it is all there is to do.
func (c controller) remember(request control.Request) (saved bool, err error) {
	if request.Do != control.Autofix || request.PR == 0 {
		return false, nil
	}
	store, err := autofixStore(c.repo)
	if err != nil {
		return false, err
	}
	return true, store.Set(request.PR, !request.On)
}

func (c controller) savedOnly(request control.Request) string {
	what := "off for PR #%d; no autoreview is open for %s, and the next one leaves the PR alone"
	if request.On {
		what = "no longer turned off for PR #%d; no autoreview is open for %s now"
	}
	return "autofix is " + fmt.Sprintf(what, request.PR, c.repo.Slug())
}

// statusJSON is what `autoreview status --json` prints.
type statusJSON struct {
	Repo       string           `json:"repo"`
	AutofixOff []int            `json:"autofix_off"`
	Runs       []control.Status `json:"runs"`
}

func (c controller) status(ctx context.Context, asJSON bool, stdout io.Writer) error {
	store, err := autofixStore(c.repo)
	if err != nil {
		return err
	}
	off, err := store.List()
	if err != nil {
		return err
	}
	runs := []control.Status{}
	for _, run := range c.runs {
		reply, err := control.Send(ctx, run, control.Request{Do: control.Report})
		if errors.Is(err, control.ErrGone) {
			continue
		}
		if err != nil {
			return fmt.Errorf("could not reach an open autoreview: %w", err)
		}
		if reply.Status != nil {
			runs = append(runs, *reply.Status)
		}
	}
	if !asJSON {
		say(stdout, "%s", control.Text(c.repo.Slug(), runs, off))
		return nil
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(statusJSON{Repo: c.repo.Slug(), AutofixOff: append([]int{}, off...), Runs: runs})
}
