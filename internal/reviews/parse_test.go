package reviews

import (
	"slices"
	"strings"
	"testing"

	"github.com/venabots/autoreview/internal/review"
)

const adrFile = `+++
paths = ["docs/adr/**"]
verdicts = "comment-only"
+++

## ADR review

Judge the decision, not the prose.
`

func TestAReviewFileGivesItsPathsItsLevelAndItsPrompt(t *testing.T) {
	got, err := Parse("adr.md", []byte(adrFile))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got.Name != "adr" || !slices.Equal(got.Paths, []string{"docs/adr/**"}) {
		t.Errorf("name and paths = %q %q", got.Name, got.Paths)
	}
	if got.Verdicts == nil || *got.Verdicts != review.VerdictsCommentOnly {
		t.Errorf("verdicts = %v, want comment-only", got.Verdicts)
	}
	if got.Prompt != "## ADR review\n\nJudge the decision, not the prose.\n" {
		t.Errorf("prompt = %q", got.Prompt)
	}
}

// With no verdicts key the review keeps the level the run gives the PR.
func TestAReviewWithoutVerdictsKeepsTheRunsLevel(t *testing.T) {
	got, err := Parse("docs.md", []byte("+++\npaths = [\"**/*.md\"]\n+++\nCheck the docs against the code.\n"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got.Verdicts != nil {
		t.Errorf("verdicts = %v, want none", *got.Verdicts)
	}
}

// A mistake in a review file is an error, never a review that covers
// nothing: read as no review, a typo would drop the rules without a word.
func TestAReviewFileWithAMistakeIsRefused(t *testing.T) {
	cases := []struct {
		name, file, why string
		text            string
	}{
		{"no header", "adr.md", "+++", "Judge the decision.\n"},
		{"no end of the header", "adr.md", "+++", "+++\npaths = [\"a/**\"]\nJudge.\n"},
		{"not toml", "adr.md", "adr.md", "+++\npaths = docs\n+++\nJudge.\n"},
		{"an unknown key", "adr.md", "verdict", "+++\npaths = [\"a/**\"]\nverdict = \"comment-only\"\n+++\nJudge.\n"},
		{"no paths", "adr.md", "paths", "+++\nverdicts = \"comment-only\"\n+++\nJudge.\n"},
		{"only exclusions", "adr.md", "paths", "+++\npaths = [\"!a/**\"]\n+++\nJudge.\n"},
		{"a bad glob", "adr.md", "/a/**", "+++\npaths = [\"/a/**\"]\n+++\nJudge.\n"},
		{"a bad level", "adr.md", "verdicts", "+++\npaths = [\"a/**\"]\nverdicts = \"never\"\n+++\nJudge.\n"},
		{"no prompt", "adr.md", "prompt", "+++\npaths = [\"a/**\"]\n+++\n\n  \n"},
		{"a name with capitals", "ADR.md", "ADR.md", adrFile},
		{"a name with a space", "my adr.md", "my adr.md", adrFile},
		{"not markdown", "adr.txt", "adr.txt", adrFile},
		{"too long", "adr.md", "bytes", adrFile + strings.Repeat("x", MaxBytes)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse(c.file, []byte(c.text))
			if err == nil || !strings.Contains(err.Error(), c.why) {
				t.Errorf("Parse = %v, want an error that names %q", err, c.why)
			}
		})
	}
}

// Windows line ends, and the byte-order mark some editors write first,
// read the same as a plain file.
func TestAReviewFileFromAWindowsEditorReadsTheSame(t *testing.T) {
	for name, raw := range map[string]string{
		"line ends":         strings.ReplaceAll(adrFile, "\n", "\r\n"),
		"a byte-order mark": "\uFEFF" + adrFile,
	} {
		got, err := Parse("adr.md", []byte(raw))
		if err != nil {
			t.Fatalf("%s: Parse: %v", name, err)
		}
		if !slices.Equal(got.Paths, []string{"docs/adr/**"}) || !strings.HasPrefix(got.Prompt, "## ADR review") {
			t.Errorf("%s: read as %+v", name, got)
		}
	}
}
