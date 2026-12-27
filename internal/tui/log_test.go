package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestTheSpinnerLeavesLogReadsToTheClock(t *testing.T) {
	m, _ := reviewingModel(t, 150, 30)
	m = press(t, m, "l")
	if err := os.WriteFile(logPath(m.snap), []byte("new log entry\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	next := send(m, m.spin.Tick())
	wantOnScreen(t, next, "⠙ #9", "skills: bundled")
	wantNotOnScreen(t, next, "new log entry")
	wantOnScreen(t, send(next, tickMsg(start.Add(time.Second))), "new log entry")
}

func TestTheLogPaneKeepsOnlyTheEndOfALongLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "autoreview.log")
	last := strings.Repeat("x", logKeep)
	for _, c := range []struct{ name, input, want string }{
		{"exactly the limit", last, last},
		{"one long line", "earlier" + last, last},
		{"a partial first line", last + "\nlatest\tentry\x1b[2J\n", "latest    entry[2J"},
		{"empty", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(c.input), 0o600); err != nil {
				t.Fatal(err)
			}
			got := logTail{}.loaded(path)
			if got.text != c.want || got.size != int64(len(c.input)) {
				t.Errorf("log size %d, tail length %d, want %d and %d", got.size, len(got.text), len(c.input), len(c.want))
			}
		})
	}
}

func TestAnUnchangedLogStillScrollsAndResizes(t *testing.T) {
	m, _ := reviewingModel(t, 150, 10)
	log := "first\n" + strings.Repeat("another entry\n", 8) + "last\n"
	if err := os.WriteFile(logPath(m.snap), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	m = press(t, m, "l")
	wantOnScreen(t, m, "last")
	up := press(t, m, "ctrl+u", "ctrl+u")
	wantNotOnScreen(t, send(up, up.spin.Tick()), "last")
	wantOnScreen(t, m, "last")
	larger := send(up, tea.WindowSizeMsg{Width: 160, Height: 30})
	wantOnScreen(t, larger, "first", "last")
}

func TestAnEmptyLogReplacesTheMissingFileMessage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "autoreview.log")
	missing := logTail{}.loaded(path)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := missing.loaded(path); got.text != "" {
		t.Errorf("empty log still shows %q", got.text)
	}
}
