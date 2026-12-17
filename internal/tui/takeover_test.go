package tui

import (
	"testing"

	"github.com/venabots/autoreview/internal/engine"
	"github.com/venabots/autoreview/internal/task"
)

func TestFixOnReviewConfirmsTheBranchAndCancelsIfItChanges(t *testing.T) {
	m, hs := newModel(t, 160, 32)
	s := snapshot()
	s.RunDir = t.TempDir()
	s.Reviews[0].PR.Head = "abc"
	m = send(m, snapshotMsg{snap: s})
	wantNotOnScreen(t, press(t, m, "t"), "Fix PR #9?")
	open := press(t, m, "f")
	wantOnScreen(t, open, "Fix PR #9?", "@alice", "alice/retry", "f fix and push")
	wantNotOnScreen(t, press(t, open, "esc"), "Fix PR #9?")
	changed := snapshot()
	changed.RunDir = s.RunDir
	changed.Reviews[0].PR.Head = "def"
	stale := send(open, snapshotMsg{snap: changed})
	wantNotOnScreen(t, stale, "Fix PR #9?")
	if len(commands(hs)) != 0 {
		t.Fatal("a fix started without confirmation")
	}
	_ = press(t, open, "f")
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

func TestReviewOffersToStopAQueuedFixButNotAFinishingFix(t *testing.T) {
	for _, state := range []engine.JobState{engine.JobQueued, engine.JobPreparing, engine.JobFinishing} {
		m, hs := newModel(t, 160, 32)
		s := snapshot()
		s.Tasks = []engine.Job{{PR: 9, Task: task.Fix, State: state, Author: "alice", Takeover: true}}
		m = send(m, snapshotMsg{snap: s})
		if state == engine.JobFinishing {
			wantNotOnScreen(t, m, "x x stops the fix")
			continue
		}
		wantOnScreen(t, m, "x x stops the fix")
		m = press(t, m, "x")
		m = send(m, snapshotMsg{snap: s})
		wantOnScreen(t, m, "Stop PR #9's task?")
		_ = press(t, m, "x")
		if len(commands(hs)) != 1 || commands(hs)[0] != (engine.StopJob{PR: 9}) {
			t.Error("fix did not stop")
		}
	}
}

func TestTheConfirmationShowsWhyTheFixBecameUnavailable(t *testing.T) {
	m, _ := newModel(t, 160, 32)
	s := snapshot()
	s.RunDir = t.TempDir()
	s.Reviews[0].PR.Head = "abc"
	m = press(t, send(m, snapshotMsg{snap: s}), "f")
	next := snapshot()
	next.ListErr = "offline"
	wantOnScreen(t, send(m, snapshotMsg{snap: next}), "refresh the PR list first")
}

func TestReviewRefusesAnActiveFixOnAnotherPRWithTheSameBranch(t *testing.T) {
	m, hs := newModel(t, 160, 32)
	s := snapshot()
	s.Tasks = []engine.Job{{PR: 7, Branch: s.Reviews[0].PR.Branch, State: engine.JobRunning, Task: task.Fix}}
	m = press(t, send(m, snapshotMsg{snap: s}), "R")
	wantOnScreen(t, m, "wait for the fix to end")
	if len(commands(hs)) != 0 {
		t.Error("asked for a review on a busy branch")
	}
}

func TestReviewDoesNotOfferToCancelAQueuedMaintainTask(t *testing.T) {
	m, _ := newModel(t, 160, 32)
	s := snapshot()
	s.Tasks = []engine.Job{{PR: 9, State: engine.JobQueued, Task: task.Fix, Author: s.Repo.Me}}
	m = send(m, snapshotMsg{snap: s})
	wantNotOnScreen(t, m, "x x stops the fix")
	wantNotOnScreen(t, press(t, m, "x"), "Stop PR #9's task?")
}

func TestStoppingAQueuedFixDoesNotRepeatAnOldNotice(t *testing.T) {
	old := engine.Job{PR: 5, State: engine.JobDone, PassDir: "first"}
	tasks := []engine.Job{{PR: 9, State: engine.JobPreparing}, old}
	if !settledBefore(tasks, 0, old) {
		t.Error("reported an old task after a cancellation")
	}
	if settledBefore(tasks, 1, engine.Job{PR: 5, State: engine.JobDone, PassDir: "next"}) {
		t.Error("missed a later task")
	}
}
