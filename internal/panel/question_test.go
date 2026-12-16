package panel

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/venabots/autoreview/internal/proc"
	"github.com/venabots/autoreview/internal/review"
)

type questionStarter struct {
	proc.Starter
	prompt string
}

func (s *questionStarter) Start(c proc.Command) (proc.Proc, error) {
	raw, err := os.ReadFile(c.Stdin)
	if err != nil {
		return nil, err
	}
	s.prompt = string(raw)
	return s.Starter.Start(c)
}

func TestAQuestionSendsTheDiffOnStdinWithReadOnlyAccess(t *testing.T) {
	starter := newFakeStarter(func(string, int) act { return act{stdout: "It adds a retry.\n"} })
	reader := &questionStarter{Starter: starter}
	a := Answerer{Root: "/repo", Slug: "acme/widgets", Agent: review.Orchestrator{Backend: "claude", Model: "opus"}, Timeout: time.Minute, Budget: "1.50", Dashp: "dash-p", Starter: reader,
		GH: func(_ context.Context, args ...string) ([]byte, error) {
			if strings.Join(args, " ") != "pr diff 9 --repo acme/widgets --color=never" {
				t.Fatalf("unexpected gh call %q", args)
			}
			return []byte("+retry\n```\n"), nil
		}}
	got, err := a.Answer(t.Context(), 9, "why?")
	if err != nil || got != "It adds a retry." {
		t.Fatalf("answer %q: %v", got, err)
	}
	c := starter.commands()[0]
	for _, flag := range []string{"--perms=read-only", "--harness=claude", "--model=opus", "--max-budget-usd=1.50", "--timeout=60"} {
		if !slices.Contains(c.Args, flag) {
			t.Errorf("missing %s in %q", flag, c.Args)
		}
	}
	if strings.Contains(strings.Join(c.Args, " "), "why?") || !strings.Contains(reader.prompt, "why?") || !strings.Contains(reader.prompt, "````diff\n+retry") {
		t.Errorf("bad prompt or arguments: %q %q", reader.prompt, c.Args)
	}
	if _, err := os.Stat(c.Stdin); !os.IsNotExist(err) {
		t.Error("prompt left on disk")
	}
}

func TestADiffFailureStartsNoAgent(t *testing.T) {
	a := Answerer{Dashp: "dash-p", GH: func(context.Context, ...string) ([]byte, error) { return nil, errors.New("unavailable") }}
	if _, err := a.Answer(t.Context(), 9, "why?"); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Errorf("error %v", err)
	}
}
