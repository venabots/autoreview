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

	"github.com/venabots/autoreview/internal/autofixoff"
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
	c, err := newController(ctx)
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

// controller is one repository, what is saved about it, and where its open
// runs listen.
type controller struct {
	slug     string
	stateDir string
	store    autofixoff.Store
}

func newController(ctx context.Context) (controller, error) {
	owner, name, err := repo.Named(ctx, gh.Exec)
	if err != nil {
		return controller{}, err
	}
	dir, ok := ledger.StateDir(os.Getenv)
	if !ok {
		return controller{}, errNoStateDir
	}
	rc := repo.Context{Owner: owner, Name: name}
	return controller{slug: rc.Slug(), stateDir: dir, store: autofixoff.In(dir, owner, name)}, nil
}

// command carries out one request and says how it went.
//
// Autofix off is written down before the open runs are looked for: a view
// that opens in between reads it. A failed write still asks them, because
// the fix that runs now is what the person wants stopped. For autofix on, a
// run that takes it writes that down itself, in the order it takes commands:
// a write from here could undo an off that came later.
func (c controller) command(ctx context.Context, request control.Request, stdout, stderr io.Writer) int {
	kept := request.Do == control.Autofix && request.PR != 0
	var saveErr error
	if kept && !request.On {
		saveErr = c.store.Set(request.PR, true)
	}
	got, err := c.ask(ctx, request)
	if err != nil {
		say(stderr, "error: %s\n", sanitize.Line(err.Error()))
		return engine.ExitFailed
	}
	if kept && request.On && !got.reached {
		saveErr = c.store.Set(request.PR, false)
	}
	for _, note := range got.did {
		say(stdout, "%s\n", sanitize.Line(note))
	}
	if saveErr != nil {
		say(stderr, "error: could not save autofix for PR #%d, so a later run will not know: %s\n", request.PR, sanitize.Line(saveErr.Error()))
	}
	switch {
	case !got.reached && !kept:
		say(stderr, "error: no autoreview is open for %s\n", c.slug)
		return engine.ExitFailed
	case !got.reached && saveErr == nil:
		say(stdout, "%s\n", c.savedOnly(request))
	case got.reached && (!got.done || got.failed):
		for _, note := range got.refused {
			say(stderr, "error: %s\n", sanitize.Line(note))
		}
		return engine.ExitFailed
	}
	if saveErr != nil {
		return engine.ExitFailed
	}
	return engine.ExitOK
}

// outcome is what the open runs made of one request between them.
type outcome struct {
	// reached says a run was there to ask, and done that one did it. failed
	// says one gave no answer, so it may still be at work on the PR.
	reached, done, failed bool
	did, refused          []string
}

// ask sends a request to the open runs. Autofix and stop go to every run. A
// fix or a review is asked of one run at a time, until one takes it or does
// not say: the next would otherwise start it a second time.
func (c controller) ask(ctx context.Context, request control.Request) (outcome, error) {
	runs, err := control.Runs(c.stateDir, c.slug)
	if err != nil {
		return outcome{}, err
	}
	once := request.Do == control.Fix || request.Do == control.Review
	var got outcome
	for _, run := range runs {
		reply, err := control.Send(ctx, run, request)
		if errors.Is(err, control.ErrGone) {
			continue
		}
		got.reached = true
		switch {
		case err != nil:
			got.failed = true
			got.refused = append(got.refused, unreachable(err))
		case reply.Done:
			got.done = true
			got.did = append(got.did, reply.Notes...)
		default:
			got.failed = got.failed || reply.Silent
			got.refused = append(got.refused, reply.Notes...)
		}
		if once && (got.done || got.failed) {
			break
		}
	}
	return got, nil
}

func unreachable(err error) string {
	return "could not reach an open autoreview: " + err.Error()
}

func (c controller) savedOnly(request control.Request) string {
	what := "off for PR #%d; no autoreview is open for %s, and the next one leaves the PR alone"
	if request.On {
		what = "no longer turned off for PR #%d; no autoreview is open for %s now"
	}
	return "autofix is " + fmt.Sprintf(what, request.PR, c.slug)
}

// statusJSON is what `autoreview status --json` prints.
type statusJSON struct {
	Repo       string           `json:"repo"`
	AutofixOff []int            `json:"autofix_off"`
	Runs       []control.Status `json:"runs"`
}

// status prints every run that answers. One that does not is an error at the
// end, and must not hide the others.
func (c controller) status(ctx context.Context, asJSON bool, stdout io.Writer) error {
	off, err := c.store.List()
	if err != nil {
		return err
	}
	sockets, err := control.Runs(c.stateDir, c.slug)
	if err != nil {
		return err
	}
	runs := []control.Status{}
	var failed error
	for _, socket := range sockets {
		reply, err := control.Send(ctx, socket, control.Request{Do: control.Report})
		switch {
		case errors.Is(err, control.ErrGone):
		case err != nil:
			failed = errors.New(unreachable(err))
		case reply.Status == nil:
			failed = errors.New("an open autoreview gave no status")
		default:
			runs = append(runs, *reply.Status)
		}
	}
	if asJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		return errors.Join(encoder.Encode(statusJSON{Repo: c.slug, AutofixOff: append([]int{}, off...), Runs: runs}), failed)
	}
	if len(runs) > 0 || failed == nil {
		say(stdout, "%s", control.Text(c.slug, runs, off))
	}
	return failed
}
