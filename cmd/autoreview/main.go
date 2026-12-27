// Command autoreview is one place to review your team's PRs and handle
// your own.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"syscall"
	"time"

	xterm "github.com/charmbracelet/x/term"

	"github.com/venabots/autoreview/internal/cli"
	"github.com/venabots/autoreview/internal/clipboard"
	"github.com/venabots/autoreview/internal/control"
	"github.com/venabots/autoreview/internal/engine"
	"github.com/venabots/autoreview/internal/gh"
	"github.com/venabots/autoreview/internal/mine"
	"github.com/venabots/autoreview/internal/prs"
	"github.com/venabots/autoreview/internal/repo"
	"github.com/venabots/autoreview/internal/riskcheck"
	"github.com/venabots/autoreview/internal/sanitize"
	"github.com/venabots/autoreview/internal/session"
	"github.com/venabots/autoreview/internal/stats"
	"github.com/venabots/autoreview/internal/term"
	"github.com/venabots/autoreview/internal/tui"
)

// version is set at build time with -ldflags "-X main.version=...". A
// source tarball has no VCS data to stamp, so the build has to say it.
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	// Before anything starts, so that no process started from here on
	// inherits it. The risk script gets it handed in.
	riskToken := withhold(riskcheck.TokenVariable)
	// A subcommand is the first argument and nothing else. A PR number can
	// never be read as one, and a flag before it is an error cli.Parse names.
	if len(args) > 0 && args[0] == cli.Stats {
		return stats.Run(args[1:], os.Getenv, time.Now(), xterm.IsTerminal(os.Stdout.Fd()), stdout, stderr)
	}
	if len(args) > 0 && args[0] == cli.Panel {
		return runPanel(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == cli.Setup {
		return runSetup(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == cli.Doctor {
		return runDoctor(args[1:], stdout, stderr)
	}
	if len(args) > 0 && slices.Contains(control.Commands, args[0]) {
		return runControl(args, stdout, stderr)
	}

	// The flags are read once, with the settings file, so a check that joins
	// two values sees both. --help and --version are answered before any
	// value is checked, and work whatever the file says: a file that cannot
	// be read parses as none for them.
	file, fileErr := settings(os.Getenv)
	cfg, err := cli.ParseWith(args, os.Getenv, file)
	switch {
	case err == nil && cfg.Help:
		say(stdout, "%s", cli.Help)
		return engine.ExitOK
	case err == nil && cfg.Version:
		say(stdout, "autoreview %s\n", version)
		return engine.ExitOK
	case fileErr != nil:
		say(stderr, "error: %s\n", sanitize.Line(fileErr.Error()))
		return engine.ExitFailed
	case err != nil:
		say(stderr, "error: %s\nsee autoreview --help\n", sanitize.Line(err.Error()))
		return engine.ExitFailed
	}

	// A closed pipe must end a write with an error, not end the process:
	// `autoreview --headless | head` would otherwise die with work running.
	signal.Ignore(syscall.SIGPIPE)

	rc, err := repo.Load(context.Background(), gh.Exec, git)
	if err != nil {
		// The message can carry a line gh printed, which can carry text
		// GitHub sent. It is drawn on a terminal like any other.
		say(stderr, "error: %s\n", sanitize.Line(err.Error()))
		return engine.ExitFailed
	}
	if err := cli.CheckAuthors(cfg.Authors, rc.Me); err != nil {
		say(stderr, "error: %s\n", sanitize.Line(err.Error()))
		return engine.ExitFailed
	}

	screen := wantsScreen(cfg.View, stderr)
	// The first run in the view asks for the settings. A run that prints
	// plain lines never asks: nobody may be there to answer.
	if screen && needsSetup(file) {
		next, err := firstRun(file, stdout, stderr)
		if err == nil {
			cfg, err = cli.ParseWith(args, os.Getenv, next)
		}
		if err != nil {
			return setupEnded(err, stderr)
		}
	}
	if !screen {
		return runHeadless(cfg, rc, riskToken, stdout, stderr)
	}
	return runScreen(cfg, rc, riskToken, stdout, stderr)
}

// withhold takes name out of autoreview's environment and returns what it
// held. Every process autoreview starts inherits that environment, but for
// the risk script, which is handed one of its own, and a reviewer or a
// panelist runs a PR's code: a token left in it would be the PR's author's
// to read. It keeps the token out of what a child inherits only: the
// environment autoreview was started with stays where a program of the same
// user can read it, in /proc/<pid>/environ on Linux and through ps -E on
// macOS.
func withhold(name string) string {
	value := os.Getenv(name)
	_ = os.Unsetenv(name)
	return value
}

// say writes a message for a person. A failed write has nowhere better to
// be reported than the stream that just failed.
func say(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}

// wantsScreen decides between the view and plain lines. The view needs a
// terminal to draw on and one to read keys from. Asked for without one, the
// run says so and prints plain lines, as a run without the flag would.
func wantsScreen(view cli.View, stderr io.Writer) bool {
	onTerminal := xterm.IsTerminal(os.Stdout.Fd()) && xterm.IsTerminal(os.Stdin.Fd())
	switch view {
	case cli.ViewPlain:
		return false
	case cli.ViewScreen:
		if !onTerminal {
			say(stderr, "note: --tui needs a terminal; printing plain lines\n")
		}
	}
	return onTerminal
}

// engineConfig is how the run loops.
//
//   - The view watches: it looks every --watch minutes, reviews what has
//     become ready, and rests a reviewed PR for the --babysit interval.
//     It also autofixes your PRs. --once makes it one pass that holds,
//     with autofix off.
//   - Off a terminal, --watch does the same and never ends by itself.
//   - Off a terminal, --babysit makes a pass every --babysit minutes and
//     ends when nothing is left.
//   - Otherwise a run makes one pass, after it waits for checks that are
//     still running.
func engineConfig(cfg cli.Config, rc repo.Context, screen bool) engine.Config {
	c := engine.Config{
		Repo:              rc,
		Gates:             prs.Gates{CI: !cfg.SkipCI, Stack: !cfg.Stacked},
		Only:              cfg.Only,
		Authors:           cfg.Authors,
		MaxPasses:         cfg.MaxPasses,
		MaxIdle:           cfg.MaxIdle,
		AutofixCap:        cfg.AutofixCap,
		ApproveAuthors:    cfg.ApproveAuthors,
		ApproveOthersUpTo: cfg.ApproveOthersUpTo,
		AutofixApproved:   cfg.AutofixApproved,
		Panelists:         cfg.Panelists,
		Verdicts:          cfg.Verdicts,
	}
	switch {
	case screen || cfg.WatchGiven:
		c.Watch = cfg.Watch.Duration
		c.Loop = engine.LoopWatch
		c.Watching = !cfg.Once
		c.Autofix = screen && !cfg.Once && !cfg.NoAutofix
		c.Rest = cfg.Babysit.Duration
	case cfg.BabysitGiven:
		c.Watch = cfg.Babysit.Duration
		c.Loop = engine.LoopBabysit
		c.Watching = true
	case !cfg.SkipCI:
		c.CIWait = cfg.CIWait.Duration
	}
	return c
}

func deps(cfg cli.Config, rc repo.Context) engine.Deps {
	opts := prs.Options{Me: rc.Me, All: cfg.All, Dependabot: cfg.Dependabot, Authors: cfg.Authors}
	return engine.Deps{
		List: func(ctx context.Context) (prs.Listing, error) {
			return prs.List(ctx, gh.Exec, rc.Owner, rc.Name, opts)
		},
		Mine: func(ctx context.Context, bots bool) ([]mine.PR, error) {
			return mine.ListWith(ctx, gh.Exec, rc.Owner, rc.Name, bots)
		},
	}
}

// stopOnSignal turns the three signals that end a session into one Quit.
// A hangup is handled like an interrupt: a closed terminal must stop the
// run as surely as ctrl-C does.
func stopOnSignal(eng *engine.Engine) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-signals
		eng.Do(engine.Quit{})
	}()
}

func git(ctx context.Context, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, "git", args...).Output()
}

// actions is what the view can do outside itself: open a PR in the
// browser, find and reopen a review in a new terminal, and open the
// settings file in the person's editor.
func actions(rc repo.Context) tui.Actions {
	return tui.Actions{
		Open: func(ctx context.Context, pr int) error {
			// The repo is named, so the call does not depend on the
			// directory gh happens to run in.
			_, err := gh.Exec(ctx, "pr", "view", strconv.Itoa(pr), "--web", "--repo", rc.Slug())
			return err
		},
		OpenTab: func(ctx context.Context, label, command string) (string, error) {
			return term.Opened(term.Open(ctx, term.Exec, term.OSEnv(), label, command))
		},
		ResumeCommand:  term.ResumeCommand,
		EarlierSession: earlierSession(rc, os.Getenv, session.InUse),
		Transcript:     session.StoreIn(session.ConfigDir(os.Getenv)).Transcript,
		Copy: func(ctx context.Context, text string) error {
			return clipboard.Copy(ctx, exec.LookPath, os.Getenv, clipboard.Exec, text)
		},
		EditSettings: editSettings(os.Getenv),
	}
}
