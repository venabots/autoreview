package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTakingOverStartsOneFixOnTheConfirmedBranch(t *testing.T) {
	fixtures := sandbox(t)
	withOrigin(t)
	installSkill(t, "babysit-pr")
	if out, err := exec.Command("git", "push", "--quiet", "origin", "HEAD:refs/heads/alice/add-retry-logic").CombinedOutput(); err != nil {
		t.Fatalf("create sandbox branch: %v: %s", err, out)
	}
	head, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	prs, err := os.ReadFile(filepath.Join(fixtures, "prs.json"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, fixtures, "prs.json", strings.Replace(string(prs), "sha9", strings.TrimSpace(string(head)), 1))

	term := inTerminal(t, "--once", "9")
	term.waitFor(enterAltScreen)
	time.Sleep(1500 * time.Millisecond)
	term.press("tt")
	waitForCall(t, fixtures, "/babysit-pr 9")
	time.Sleep(1500 * time.Millisecond)
	term.press("qq")
	drawn := term.finish()
	if !strings.Contains(drawn[strings.LastIndex(drawn, leaveAltScreen):], "1 task: 1 pushed") {
		t.Error("missing task result")
	}
	wantCooked(t, drawn)
}
