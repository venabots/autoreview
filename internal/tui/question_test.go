package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/venabots/autoreview/internal/engine"
)

var questionKey = tea.KeyPressMsg{Code: 'q', Text: "Q", Mod: tea.ModShift}

func TestAQuestionStaysOnTheSelectedPRAndLeavesFocusAlone(t *testing.T) {
	m, hs := newModel(t, 160, 32)
	input := send(m, questionKey)
	wantOnScreen(t, input, "ask #9", "enter to ask")
	_ = press(t, input, "esc")
	_ = press(t, input, "enter")
	if len(commands(hs)) != 0 {
		t.Fatal("empty or canceled question ran")
	}
	input = send(input, tea.PasteMsg{Content: "What changed?"})
	_ = press(t, input, "enter")
	ask := engine.Ask{PR: 9, Text: "What changed?"}
	if got := commands(hs); len(got) != 1 || got[0] != ask {
		t.Fatalf("sent %v", got)
	}
	s := snapshot()
	s.Question = &engine.Question{Ask: ask, State: engine.JobRunning}
	pending := send(m, snapshotMsg{snap: s})
	wantOnScreen(t, pending, "What changed?", "waiting for an answer")
	done := snapshot()
	done.Question = &engine.Question{Ask: ask, State: engine.JobDone, Answer: "one\x1b[2J\u202E change"}
	result := send(pending, snapshotMsg{snap: done})
	wantOnScreen(t, result, "one[2J change")
	if strings.Contains(result.View().Content, "\x1b[2J") || strings.Contains(result.View().Content, "\u202E") {
		t.Fatal("unsafe answer")
	}
	wantNotOnScreen(t, press(t, result, "j"), "one[2J change")
	wantOnScreen(t, press(t, result, "tab"), "My own work")
}

func TestAQuestionDoesNotMoveToANewSelection(t *testing.T) {
	m, hs := newModel(t, 160, 30)
	m = typeText(t, send(m, questionKey), "why")
	next := snapshot()
	next.Reviews = next.Reviews[1:]
	m = send(m, snapshotMsg{snap: next})
	_ = press(t, m, "enter")
	if len(commands(hs)) != 0 {
		t.Fatal("question went to another PR")
	}
}

func TestPastingAQuestionCannotReorderTheEditor(t *testing.T) {
	m, _ := newModel(t, 160, 32)
	input := send(send(m, questionKey), tea.PasteMsg{Content: "Why\u202E now?"})
	if input.input.Value() != "Why now?" {
		t.Fatalf("unsafe editor value %q", input.input.Value())
	}
}

func TestAQuestionOnMaintainShowsAnErrorWithItsPR(t *testing.T) {
	m, hs := newModel(t, 160, 32)
	m = press(t, m, "tab")
	input := typeText(t, send(m, questionKey), "why")
	m = press(t, input, "enter")
	ask := engine.Ask{PR: 4, Text: "why"}
	if got := commands(hs); len(got) != 1 || got[0] != ask {
		t.Fatalf("sent %v", got)
	}
	s := snapshot()
	s.Question = &engine.Question{Ask: ask, State: engine.JobFailed, Error: "diff failed"}
	wantOnScreen(t, send(m, snapshotMsg{snap: s}), "diff failed", "My own work")
}
