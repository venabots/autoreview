//go:build compact

package tui

import (
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestTheCompactBuildShowsTheReviewAsMarkdownSource(t *testing.T) {
	m, _ := reviewingModel(t, 150, 40)
	m = press(t, m, "j", "j")
	wantOnScreen(t, m, "# Overview", "The change adds a **retry** to the checkout.", "`src/pay.rs:88`")
}

func TestTheCompactBuildWrapsAndCleansTheReview(t *testing.T) {
	path := t.TempDir() + "/review.md"
	raw := "a\tb\x1b[2J\u202E\n" + strings.Repeat("日本語", 12) + "\n"
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	got := reviewText{}.loaded(path, 20, true).rendered
	if strings.ReplaceAll(got, "\n", "") != "a    b[2J"+strings.Repeat("日本語", 12) {
		t.Errorf("review = %q", got)
	}
	for _, line := range strings.Split(got, "\n") {
		if ansi.StringWidth(line) > 20 {
			t.Errorf("line exceeds 20 columns: %q", line)
		}
	}
}

// The word wrap can leave a dash past the edge, and the viewport cuts what
// does not fit. A command in a review would then read as a different one.
func TestTheCompactBuildKeepsEveryDashInsideThePane(t *testing.T) {
	source := "git checkout trunk -- src"
	for width := 1; width <= len(source); width++ {
		got := markdown(source, width, true)
		if unspaced(got) != unspaced(source) {
			t.Errorf("at %d columns the text became %q", width, got)
		}
		for _, line := range strings.Split(got, "\n") {
			if ansi.StringWidth(line) > width {
				t.Errorf("at %d columns the line %q is too wide", width, line)
			}
		}
	}
}

func unspaced(s string) string {
	return strings.Join(strings.Fields(s), "")
}

func TestTheCompactBuildAddsNoBlankLineBeforeADash(t *testing.T) {
	if got, want := markdown("go test -race", 7, true), "go test\n-race"; got != want {
		t.Errorf("the wrapped command is %q, want %q", got, want)
	}
}
