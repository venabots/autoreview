package term

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func inHerdrApp() Env {
	return envOf("darwin", []string{"hc", "herdr-app"}, map[string]string{
		"HC_TERMINAL_ID": "t1ws", "TERM_PROGRAM": "ghostty",
	})
}

// slowWindow is a herdr-app that refuses a peek until it has heard of the
// terminal: the first refused peeks fail, and the rest succeed.
type slowWindow struct {
	recorder
	refused int
}

func (w *slowWindow) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	out, err := w.recorder.run(ctx, name, args...)
	if name == "herdr-app" && w.refused > 0 {
		w.refused--
		return nil, errors.New(`no running terminal "t7"`)
	}
	return out, err
}

func newSlowWindow(refused int) *slowWindow {
	return &slowWindow{recorder: *answering(), refused: refused}
}

func TestHerdrAppRunsTheCommandInAHerdrCoreTerminalAndPeeksAtIt(t *testing.T) {
	rec := answering()
	kind, err := open(t, rec.run, inHerdrApp(), resumeLabel, resumeCommand)
	if err != nil || kind != HerdrApp {
		t.Fatalf("Open = %q, %v; want Herdr and no error", kind.Name(), err)
	}
	want := []call{
		{"hc", []string{"run", "--bg", "--json", "--no-notify", "--outlive-parent", "--", resumeCommand}},
		{"herdr-app", []string{"do", "terminal.peek", "--terminal", "t7"}},
	}
	if len(rec.calls) != len(want) {
		t.Fatalf("Open ran %v, want %d calls", rec.steps(), len(want))
	}
	for i, w := range want {
		if got := rec.calls[i]; got.name != w.name || !slices.Equal(got.args, w.args) {
			t.Errorf("call %d = %s %q\nwant     %s %q", i, got.name, got.args, w.name, w.args)
		}
	}
}

func TestThePeekWaitsForTheWindowToHearOfTheTerminal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		window := newSlowWindow(3)
		began := time.Now()
		if _, err := Open(context.Background(), window.run, inHerdrApp(), resumeLabel, resumeCommand); err != nil {
			t.Fatalf("Open: %v", err)
		}
		if got := window.steps(); len(got) != 5 {
			t.Errorf("Open ran %v, want hc run and then four peeks", got)
		}
		if waited := time.Since(began); waited != 3*herdrAppPoll {
			t.Errorf("Open returned after %v, want %v", waited, 3*herdrAppPoll)
		}
	})
}

func TestAPeekThatNeverWorksSaysTheSessionRunsAndHowToAttach(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		window := newSlowWindow(1000)
		began := time.Now()
		_, err := Open(context.Background(), window.run, inHerdrApp(), resumeLabel, resumeCommand)
		var hidden *NotShown
		if !errors.As(err, &hidden) || hidden.Address != "t7" {
			t.Fatalf("error = %v, want the terminal that runs the session", err)
		}
		want := `the session runs in t7 (hc attach t7), but herdr-app did not show it: no running terminal "t7"`
		if err.Error() != want {
			t.Errorf("error = %q, want %q", err, want)
		}
		if waited := time.Since(began); waited != herdrAppWait {
			t.Errorf("Open gave up after %v, want %v", waited, herdrAppWait)
		}
	})
}

func TestTheDeadlineStopsAPeekThatHangs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hanging := func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if name != "herdr-app" {
				return answering().run(ctx, name, args...)
			}
			<-ctx.Done()
			return nil, ctx.Err()
		}
		began := time.Now()
		_, err := Open(context.Background(), hanging, inHerdrApp(), resumeLabel, resumeCommand)
		if waited := time.Since(began); waited != herdrAppWait {
			t.Errorf("Open gave up after %v, want %v", waited, herdrAppWait)
		}
		var hidden *NotShown
		if !errors.As(err, &hidden) {
			t.Errorf("error = %v, want the terminal that runs the session", err)
		}
	})
}

func TestASessionHerdrAppDidNotShowIsOpenedWithHowToAttach(t *testing.T) {
	cases := []struct {
		name  string
		kind  Kind
		err   error
		where string
		fails bool
	}{
		{"a peek", HerdrApp, nil, "a Herdr peek", false},
		{"a terminal herdr-app did not show", HerdrApp, &NotShown{Address: "t7", Err: errBoom}, "terminal t7; hc attach t7", false},
		{"a failure", Cmux, errBoom, "a new cmux tab", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			where, err := Opened(c.kind, c.err)
			if where != c.where || (err != nil) != c.fails {
				t.Errorf("Opened = %q, %v; want %q and failed %v", where, err, c.where, c.fails)
			}
		})
	}
}

func TestACancelledOpenStopsPeeking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		window := newSlowWindow(1000)
		go func() {
			time.Sleep(herdrAppPoll / 2)
			cancel()
		}()
		_, _ = Open(ctx, window.run, inHerdrApp(), resumeLabel, resumeCommand)
		if got := len(window.steps()); got != 2 {
			t.Errorf("Open ran %v after its context ended, want one peek", window.steps())
		}
	})
}

func TestHcThatGivesNoTerminalStopsBeforeAPeek(t *testing.T) {
	cases := []struct {
		name string
		out  string
		want string
	}{
		{"words and no JSON", "hc: no server\n", "hc run: no terminal address in its output: hc: no server"},
		{"JSON with no address", `{"state":"live"}` + "\n", `hc run: no terminal address in its output: {"state":"live"}`},
		{"an address that could be an option", `{"address":"--all"}`, `hc run: no terminal address in its output: {"address":"--all"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := answering()
			rec.replies["hc run"] = reply{out: c.out}
			_, err := open(t, rec.run, inHerdrApp(), resumeLabel, resumeCommand)
			if err == nil || err.Error() != c.want {
				t.Errorf("error = %v, want %q", err, c.want)
			}
			if got := rec.steps(); !slices.Equal(got, []string{"hc run"}) {
				t.Errorf("Open ran %v, want it to stop after hc run", got)
			}
		})
	}
	rec := failing("hc run")
	if _, err := open(t, rec.run, inHerdrApp(), resumeLabel, resumeCommand); err == nil || !strings.HasPrefix(err.Error(), "hc run: ") || !errors.Is(err, errBoom) {
		t.Errorf("error = %v, want hc run named and its cause wrapped", err)
	}
}

func TestAnAddressOnAnotherMachineIsKept(t *testing.T) {
	rec := answering()
	rec.replies["hc run"] = reply{out: `{"address":"vps/t12"}`}
	if _, err := open(t, rec.run, inHerdrApp(), resumeLabel, resumeCommand); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if got := rec.calls[1].args; !slices.Equal(got, []string{"do", "terminal.peek", "--terminal", "vps/t12"}) {
		t.Errorf("peek got %q", got)
	}
}
