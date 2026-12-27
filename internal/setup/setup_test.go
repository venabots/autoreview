package setup

import (
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/venabots/autoreview/internal/cli"
	"github.com/venabots/autoreview/internal/config"
)

// lines gives one line for each read. The form makes a new scanner for
// each question, so a reader that handed over all the text at once would
// leave every question after the first with nothing to read.
type lines struct{ rest []string }

func (l *lines) Read(p []byte) (int, error) {
	if len(l.rest) == 0 {
		return 0, io.EOF
	}
	n := copy(p, l.rest[0]+"\n")
	l.rest = l.rest[1:]
	return n, nil
}

func current() config.Values {
	return config.Values{
		Orchestrator: "claude", Fallback: "auto", Jobs: 2, Timeout: 3600, Verdicts: "approve-and-request-changes",
		Watch: "2m", Rest: "30m", MaxPasses: 3, MaxIdle: 3, CIWait: "30m", Autofix: true, AutofixCap: 3, AutofixApproved: "conflicts", Synth: "claude",
		Set: map[string]bool{"review.timeout": true},
	}
}

// withPanel is v with a panel that the file sets.
func withPanel(v config.Values, specs ...string) config.Values {
	next := v
	next.Panelists = specs
	next.Set = map[string]bool{"review.timeout": true, "panel.panelists": true}
	return next
}

// start is a form with no shell variable, no backend on PATH and no
// history, so each test adds only what it is about.
func start() Start {
	return Start{Current: current(), Defaults: current(), Path: "/home/me/.config/autoreview/config.toml"}
}

func ask(t *testing.T, answers ...string) (config.Values, string, error) {
	t.Helper()
	return askWith(t, start(), answers...)
}

func askWith(t *testing.T, s Start, answers ...string) (config.Values, string, error) {
	t.Helper()
	var out strings.Builder
	got, err := Ask(s, Terminal{In: &lines{rest: answers}, Out: &out, Accessible: true})
	return got, out.String(), err
}

func TestTheFormReturnsTheAnswersAndKeepsWhatItDidNotAsk(t *testing.T) {
	got, out, err := ask(t, "codex:gpt-5.5", "0", "claude:opus-4.8 codex", "3", "2", "1h", "5m", "n", "5", "2", "4", save)
	if err != nil {
		t.Fatalf("Ask: %v\n%s", err, out)
	}
	want := current()
	want.Orchestrator, want.Panelists, want.Verdicts = "codex:gpt-5.5", []string{"claude:opus-4.8", "codex"}, "comment-only"
	want.MaxPasses, want.Rest, want.Watch, want.AutofixCap, want.Jobs = 2, "1h", "5m", 5, 4
	want.Autofix, want.AutofixApproved = false, "comments"
	want.Set = map[string]bool{"review.orchestrator": true, "panel.panelists": true, "review.verdicts": true, "loop.max_passes": true,
		"loop.rest": true, "loop.watch": true, "mine.autofix": true, "mine.autofix_cap": true, "mine.autofix_approved": true, "review.jobs": true, "review.timeout": true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Ask = %+v, want %+v", got, want)
	}
	if !strings.Contains(out, "These go to /home/me/.config/autoreview/config.toml") {
		t.Errorf("the form does not say where the settings go:\n%s", out)
	}
}

// A bad answer is asked again, with the reason, and never comes back.
func TestABadAnswerIsAskedAgain(t *testing.T) {
	got, out, err := ask(t, "gemini", "claude", "0", "codex", "", "1", "0", "3", "soon", "30m", "2m", "y", "3", "1", "2", save)
	if err != nil {
		t.Fatalf("Ask: %v\n%s", err, out)
	}
	if got.Orchestrator != "claude" || len(got.Panelists) != 0 || got.MaxPasses != 3 || got.Rest != "30m" {
		t.Errorf("Ask = %+v", got)
	}
	for _, reason := range []string{"unknown orchestrator", "a panel of one never approves", "a whole number from 1 to 1000", "invalid wait interval"} {
		if !strings.Contains(out, reason) {
			t.Errorf("the form does not say %q:\n%s", reason, out)
		}
	}
}

func TestTheChecksMatchTheFlags(t *testing.T) {
	for _, c := range []struct {
		check func(string) error
		ok    []string
		bad   []string
	}{
		{orchestratorBeside("auto", "claude"), []string{"claude", "codex:gpt-5.5"}, []string{"gemini", "codex:"}},
		{upTo(100), []string{"1", " 12 ", "100"}, []string{"0", "-1", "two", "", "101"}},
		{orchestratorBeside("codex", "claude"), []string{"claude", "codex:gpt-5.5"}, []string{"codex"}},
		// The agent the form showed is no choice, so it does not clash.
		{orchestratorBeside("claude", "claude"), []string{"claude"}, []string{}},
		// Shown from the file, it is written back as a value: the clash
		// stays, so the form says so.
		{orchestratorBeside("claude", ""), nil, []string{"claude"}},
		{orchestratorBeside("auto", "claude"), []string{"claude", "codex"}, nil},
		{interval, []string{"30", "30m", "2h"}, []string{"0", "soon", ""}},
	} {
		for _, raw := range c.ok {
			if err := c.check(raw); err != nil {
				t.Errorf("%q refused: %v", raw, err)
			}
		}
		for _, raw := range c.bad {
			if c.check(raw) == nil {
				t.Errorf("%q passed", raw)
			}
		}
	}
}

// Enter on a value the form shows keeps it unchosen. Written as a value, a
// default of today would never change for that person again.
func TestAnAnswerThatKeepsTheDefaultIsNotAChoice(t *testing.T) {
	got, out, err := ask(t, "claude", "0", "", "1", "3", "30m", "2m", "y", "3", "1", "2", save)
	if err != nil {
		t.Fatalf("Ask: %v\n%s", err, out)
	}
	if !reflect.DeepEqual(got.Set, map[string]bool{"review.timeout": true}) {
		t.Errorf("Set = %v, want only the key the file already set", got.Set)
	}
}

// The person who sets the panel in the shell keeps it with enter, and the
// file now carries it: the variable can go.
func TestAPanelKeptFromTheShellIsWrittenToTheFile(t *testing.T) {
	s := start()
	s.Getenv = shell(map[string]string{cli.EnvPanelists: "codex:gpt-5.6-sol opencode:opencode-go/qwen3.7-max"})
	got, out, err := askWith(t, s, "claude", "0", "", "1", "3", "30m", "2m", "y", "3", "1", "2", save)
	if err != nil {
		t.Fatalf("Ask: %v\n%s", err, out)
	}
	if want := []string{"codex:gpt-5.6-sol", "opencode:opencode-go/qwen3.7-max"}; !reflect.DeepEqual(got.Panelists, want) || !got.Set["panel.panelists"] {
		t.Errorf("Panelists = %q, Set = %v, want %q chosen", got.Panelists, got.Set, want)
	}
}

func TestAPanelKeptFromThePathIsNotWritten(t *testing.T) {
	s := start()
	s.LookPath = onPath("codex", "claude")
	got, out, err := askWith(t, s, "claude", "0", "", "1", "3", "30m", "2m", "y", "3", "1", "2", save)
	if err != nil {
		t.Fatalf("Ask: %v\n%s", err, out)
	}
	if got.Panelists != nil || got.Set["panel.panelists"] {
		t.Errorf("Panelists = %q, Set = %v, want the panel left blank", got.Panelists, got.Set)
	}
}

func TestAModelUncheckedOnTheChecklistLeavesThePanel(t *testing.T) {
	s := start()
	s.LookPath = onPath("codex", "claude", "opencode")
	// The options are codex, claude, opencode, claude:opus, claude:sonnet;
	// the first three start checked. 3 unchecks opencode, 4 checks opus.
	got, out, err := askWith(t, s, "claude", "3", "4", "0", "", "1", "3", "30m", "2m", "y", "3", "1", "2", save)
	if err != nil {
		t.Fatalf("Ask: %v\n%s", err, out)
	}
	if want := []string{"codex", "claude", "claude:opus"}; !reflect.DeepEqual(got.Panelists, want) || !got.Set["panel.panelists"] {
		t.Errorf("Panelists = %q, Set = %v, want %q chosen", got.Panelists, got.Set, want)
	}
}
