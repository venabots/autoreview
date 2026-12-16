package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/venabots/autoreview/internal/engine"
	"github.com/venabots/autoreview/internal/task"
)

func TestTakingOverConfirmsTheBranchAndCancelsIfItChanges(t *testing.T) {
	m, hs := newModel(t, 160, 32)
	s := snapshot()
	s.RunDir = t.TempDir()
	s.Reviews[0].PR.Head = "abc"
	m = send(m, snapshotMsg{snap: s})
	key := tea.KeyPressMsg{Code: 't', Text: "t"}
	open := send(m, key)
	wantOnScreen(t, open, "Take over PR #9?", "@alice", "alice/retry", "push")
	wantNotOnScreen(t, press(t, open, "esc"), "Take over PR #9?")
	changed := snapshot()
	changed.RunDir = s.RunDir
	changed.Reviews[0].PR.Head = "def"
	stale := send(open, snapshotMsg{snap: changed})
	wantNotOnScreen(t, stale, "Take over PR #9?")
	if len(commands(hs)) != 0 {
		t.Fatal("a fix started without confirmation")
	}
	_ = send(open, key)
	if got := commands(hs); len(got) != 1 || got[0] != (engine.TakeOver{PR: 9, Head: "abc", Branch: "alice/retry", Author: "alice"}) {
		t.Fatalf("sent %v", got)
	}
}

func TestAReviewRowShowsTheFixAndCanStopIt(t *testing.T) {
	m, hs := newModel(t, 160, 32)
	s := snapshot()
	s.Tasks = []engine.Job{{PR: 9, Task: task.Fix, State: engine.JobRunning, StartedAt: start}}
	m = send(m, snapshotMsg{snap: s})
	wantOnScreen(t, m, "#9 · fixing", "x x stops")
	m = press(t, m, "x")
	wantOnScreen(t, m, "Stop PR #9's task?")
	_ = press(t, m, "x")
	if len(commands(hs)) != 1 || commands(hs)[0] != (engine.StopJob{PR: 9}) {
		t.Fatal("fix did not stop")
	}
}
