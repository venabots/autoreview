package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/venabots/autoreview/internal/control"
	"github.com/venabots/autoreview/internal/engine"
	"github.com/venabots/autoreview/internal/repo"
)

// brokenBuild makes your PR one that autofix fixes as soon as it sees it.
func brokenBuild(t *testing.T, fixtures string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(fixtures, "mine.json"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, fixtures, "mine.json", strings.Replace(string(raw), "SUCCESS", "FAILURE", 1))
}

// waitForStatus asks the open view until what it prints has text.
func waitForStatus(t *testing.T, text string) {
	t.Helper()
	last := ""
	for range 250 {
		last, _, _ = autoreview(t, "status")
		if strings.Contains(last, text) {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("the status never said %q; it said:\n%s", text, last)
}

// waitUntilIdle waits for the fix that was stopped to be collected.
func waitUntilIdle(t *testing.T) {
	t.Helper()
	last := ""
	for range 250 {
		last, _, _ = autoreview(t, "status", "--json")
		if strings.Contains(last, `"jobs": []`) {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("something still runs:\n%s", last)
}

func wantRun(t *testing.T, wantCode int, wantOut, wantErr string, args ...string) {
	t.Helper()
	stdout, stderr, code := autoreview(t, args...)
	if code != wantCode || !strings.Contains(stdout, wantOut) || !strings.Contains(stderr, wantErr) {
		t.Errorf("autoreview %s: exit %d, stdout %q, stderr %q; want %d, %q, %q", strings.Join(args, " "), code, stdout, stderr, wantCode, wantOut, wantErr)
	}
}

func TestAutofixOffFromAnotherTerminalStopsTheFixInTheView(t *testing.T) {
	fixtures := sandbox(t)
	brokenBuild(t, fixtures)
	withOrigin(t)
	installSkill(t, "babysit-pr")
	t.Setenv("FAKE_DASHP_SLEEP", "30")
	term := inTerminal(t, "4")
	term.waitFor(enterAltScreen)
	waitForCall(t, fixtures, "/babysit-pr 4")
	waitForStatus(t, "autofix on ")

	wantRun(t, 0, "autofix is off for PR #4\nstopped the task on PR #4\n", "", "autofix", "off", "4")
	waitForStatus(t, "autofix off")
	waitUntilIdle(t)
	wantRun(t, 1, "", "nothing is running on PR #4", "stop", "4")
	wantRun(t, 0, "fixing PR #4\n", "", "fix", "4")
	wantRun(t, 0, "stopped the task on PR #4\n", "", "stop", "4")
	term.press("qq")
	term.finish()

	wantRun(t, 0, "no autoreview is open for ", "", "status")
	wantRun(t, 0, "autofix is off for #4\n", "", "status")
}

func TestAutofixOffWithNoViewOpenIsKeptForTheNextOne(t *testing.T) {
	fixtures := sandbox(t)
	brokenBuild(t, fixtures)
	withOrigin(t)
	installSkill(t, "babysit-pr")
	wantRun(t, 0, "autofix is off for PR #4; no autoreview is open for ", "", "autofix", "off", "4")

	term := inTerminal(t, "4")
	term.waitFor(enterAltScreen)
	waitForStatus(t, "autofix off")
	time.Sleep(time.Second)
	term.press("qq")
	term.finish()
	for _, call := range dashpCalls(t, fixtures) {
		if strings.Contains(call, "/babysit-pr") {
			t.Errorf("autofix took over a PR it was told to leave alone: %q", call)
		}
	}
	wantRun(t, 0, "autofix is no longer turned off for PR #4", "", "autofix", "on", "4")
}

func TestACommandWithNoViewOpenFailsAndSaysSo(t *testing.T) {
	sandbox(t)
	for _, args := range [][]string{{"stop", "4"}, {"fix", "4"}, {"review", "9"}, {"autofix", "off", "all"}} {
		wantRun(t, 1, "", "error: no autoreview is open for ", args...)
	}
	wantRun(t, 1, "", "see autoreview autofix --help", "autofix", "4")
	wantRun(t, 0, "Usage: autoreview autofix off PR", "", "stop", "--help")
}

func TestTheStatusAsJSONHasEmptyListsAndNoNull(t *testing.T) {
	sandbox(t)
	stdout, _, code := autoreview(t, "status", "--json")
	var got statusJSON
	if err := json.Unmarshal([]byte(stdout), &got); err != nil || code != 0 {
		t.Fatalf("exit %d, %v:\n%s", code, err, stdout)
	}
	if got.Repo == "" || got.Runs == nil || got.AutofixOff == nil {
		t.Errorf("status = %+v, want the repository and two empty lists", got)
	}
}

// openRun is a run that answers each request with reply, and the requests it
// got.
func openRun(t *testing.T, reply control.Reply) *[]control.Request {
	t.Helper()
	got := &[]control.Request{}
	server, err := control.Listen(filepath.Join(os.Getenv("XDG_STATE_HOME"), "autoreview"), "acme/widgets", func(r control.Request) control.Reply {
		*got = append(*got, r)
		return reply
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	return got
}

func TestAutofixOffReachesTheOpenRunWhenItCannotBeSaved(t *testing.T) {
	sandbox(t)
	got := openRun(t, control.Reply{Done: true, Notes: []string{"autofix is off for PR #4"}})
	// A file where the directory should be makes every save fail.
	write(t, filepath.Join(os.Getenv("XDG_STATE_HOME"), "autoreview"), "autofix-off", "")
	wantRun(t, 1, "autofix is off for PR #4", "could not save autofix for PR #4", "autofix", "off", "4")
	if len(*got) != 1 {
		t.Errorf("the open run was asked %v, want one request", *got)
	}
}

func TestAutofixOnThatIsRefusedKeepsThePROff(t *testing.T) {
	sandbox(t)
	wantRun(t, 0, "autofix is off for PR #4", "", "autofix", "off", "4")
	openRun(t, control.Reply{Notes: []string{"not now"}})
	wantRun(t, 1, "", "error: not now", "autofix", "on", "4")
	store, err := autofixStore(repo.Context{Owner: "acme", Name: "widgets"})
	if err != nil {
		t.Fatal(err)
	}
	if off, err := store.List(); err != nil || !slices.Equal(off, []int{4}) {
		t.Errorf("off = %v, %v; want PR #4 still off", off, err)
	}
}

func TestARunThatGivesNoAnswerFailsTheCommand(t *testing.T) {
	sandbox(t)
	openRun(t, silent)
	wantRun(t, 1, "", "did not answer", "autofix", "off", "4")
	wantRun(t, 1, "", "did not answer", "stop", "4")
}

func TestACommandSentWhileTheRunStartsWaitsForItsEngine(t *testing.T) {
	sandbox(t)
	c, err := listen(repo.Context{Owner: "acme", Name: "widgets"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.close)
	time.AfterFunc(200*time.Millisecond, func() { c.attach(engine.New(engine.Config{}, engine.Deps{})) })
	wantRun(t, 0, "autoreview is open for acme/widgets", "", "status")
}
