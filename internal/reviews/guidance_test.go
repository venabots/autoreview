package reviews

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/venabots/autoreview/internal/trustedref"
)

func TestAREVIEWmdCanBeInTheDirectoryOfEachChangedPathAndInEachOneAbove(t *testing.T) {
	cases := []struct {
		name    string
		changed []string
		want    []string
	}{
		{"nothing changed", nil, nil},
		{"a file at the root", []string{"go.mod"}, []string{"REVIEW.md"}},
		{"deep and shared directories, the root first", []string{"a/b/x.go", "a/b/y.go", "a-b/z.go", "a/w.go"},
			[]string{"REVIEW.md", "a-b/REVIEW.md", "a/REVIEW.md", "a/b/REVIEW.md"}},
	}
	for _, c := range cases {
		if got := guidancePaths(c.changed); !slices.Equal(got, c.want) {
			t.Errorf("%s: guidancePaths = %q, want %q", c.name, got, c.want)
		}
	}
}

// The reviewers get each REVIEW.md that covers a changed path, from the root
// down, each under the paths it covers. One beside the change is left out,
// and so is a line that names a risk script.
func TestTheReviewersGetEachREVIEWmdThatCoversTheChange(t *testing.T) {
	g := withADR().
		with(files, ok("apps/api/pay/send.go\t\nweb/new.ts\tlegacy/old.ts\n")).
		with(at("REVIEW.md", trustedCommit), ok("Root rules.\r\nRisk script: `bin/pr-risk`\r\nMore root rules.\r\n")).
		with(at("apps/api/REVIEW.md", trustedCommit), ok("API rules.\n")).
		with(at("legacy/REVIEW.md", trustedCommit), ok("Legacy rules.\n")).
		with(at("docs/REVIEW.md", trustedCommit), ok("Docs rules.\n")).
		with(at("web/REVIEW.md", trustedCommit), ok("Risk script: `bin/other`\n"))
	got := picker(t, g).Pick(context.Background(), pr9())
	if got.Failed() || !got.Standard || got.Name != "" || got.Verdicts != nil {
		t.Fatalf("Pick = %+v, want the standard review at the run's level", got)
	}
	body, err := os.ReadFile(got.File)
	if err != nil {
		t.Fatal(err)
	}
	want := "# REVIEW.md: covers every path\n\nRoot rules.\nMore root rules.\n\n" +
		"# apps/api/REVIEW.md: covers paths under apps/api/\n\nAPI rules.\n\n" +
		"# legacy/REVIEW.md: covers paths under legacy/\n\nLegacy rules.\n"
	if !strings.HasSuffix(string(body), want) {
		t.Errorf("the reviewers get %q, want it to end with %q", body, want)
	}
}

// A review the repository defines and the REVIEW.md files go together.
func TestAChosenReviewComesBeforeTheGuidance(t *testing.T) {
	got := picker(t, withADR().with(at("docs/REVIEW.md", trustedCommit), ok("Docs rules.\n"))).Pick(context.Background(), pr9())
	body, err := os.ReadFile(got.File)
	if err != nil || got.Name != "adr" {
		t.Fatalf("Pick = %+v, %v", got, err)
	}
	own, guide := strings.Index(string(body), "## ADR review"), strings.Index(string(body), "# docs/REVIEW.md: covers paths under docs/")
	if own != 0 || guide < own {
		t.Errorf("the reviewers get %q", body)
	}
}

// Guidance that is too long is refused whole. Cut short, it could lose the
// part that matters, and nobody would know.
func TestGuidanceOverALimitIsAnErrorAndIsNeverCut(t *testing.T) {
	full := strings.Repeat("a", MaxBytes)
	cases := []struct {
		name  string
		texts []trustedref.Text
		why   string
	}{
		{"at both limits", []trustedref.Text{{Path: "REVIEW.md", Body: full}, {Path: "a/REVIEW.md", Body: full}}, ""},
		{"one file too long", []trustedref.Text{{Path: "a/REVIEW.md", Body: full + "a"}}, "a/REVIEW.md holds 32769 bytes"},
		{"too much together", []trustedref.Text{{Path: "REVIEW.md", Body: full}, {Path: "a/REVIEW.md", Body: full}, {Path: "b/REVIEW.md", Body: "b"}}, "the 3 REVIEW.md files that cover this PR hold 65537 bytes"},
	}
	for _, c := range cases {
		_, err := renderGuidance(c.texts)
		if (c.why == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %v, want %q", c.name, err, c.why)
		}
	}
}
