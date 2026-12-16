package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAskingAPrivateQuestionUsesTheSelectedDiff(t *testing.T) {
	dir := sandbox(t)
	t.Setenv("FAKE_PANEL_DIR", "")
	term := inTerminal(t, "--once", "--no-post", "9")
	term.waitFor(enterAltScreen)
	time.Sleep(1500 * time.Millisecond)
	term.press("Qwhy?\r")
	waitForCall(t, dir, "--perms=read-only")
	term.press("qq")
	wantCooked(t, term.finish())
	if _, err := os.Stat(filepath.Join(dir, "posted.log")); !os.IsNotExist(err) {
		t.Fatal("question posted")
	}
	for _, call := range dashpCalls(t, dir) {
		if strings.Contains(call, "why?") {
			t.Fatal("question passed in argv")
		}
	}
}
