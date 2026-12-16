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
