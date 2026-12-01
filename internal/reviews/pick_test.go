package reviews

import (
	"slices"
	"strings"
	"testing"

	"github.com/venabots/autoreview/internal/review"
)

func defined(name string, paths ...string) Review {
	return Review{Name: name, Paths: paths, Prompt: "Review it as " + name + "."}
}

// A PR gets a review only when the review covers every path it changes. A
// PR that changes an ADR and code gets the standard review: one ADR file
// must not soften the review of the code beside it.
func TestAPRGetsTheReviewThatCoversEveryPathItChanges(t *testing.T) {
	set := []Review{
		defined("adr", "docs/adr/**"),
		defined("migration", "**/migrations/**"),
	}
	cases := []struct {
		name    string
		changed []string
		want    string
	}{
		{"only ADRs", []string{"docs/adr/0001.md", "docs/adr/0002.md"}, "adr"},
		{"an ADR and code", []string{"docs/adr/0001.md", "main.go"}, ""},
		{"only code", []string{"main.go"}, ""},
		{"migrations in two packages", []string{"api/migrations/1.sql", "db/migrations/2.sql"}, "migration"},
		{"nothing changed", nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok, err := Pick(set, c.changed)
			if err != nil {
				t.Fatalf("Pick: %v", err)
			}
			if ok != (c.want != "") || got.Name != c.want {
				t.Errorf("Pick = %q %v, want %q", got.Name, ok, c.want)
			}
		})
	}
}

// A path that a ! glob names is outside the review, so two reviews can
// split a tree between them.
func TestAnExcludedPathIsOutsideTheReview(t *testing.T) {
	set := []Review{
		defined("docs", "**/*.md", "!docs/adr/**"),
		defined("adr", "docs/adr/**"),
	}
	for changed, want := range map[string]string{"README.md": "docs", "docs/adr/0001.md": "adr"} {
		got, ok, err := Pick(set, []string{changed})
		if err != nil || !ok || got.Name != want {
			t.Errorf("Pick(%s) = %q %v %v, want %q", changed, got.Name, ok, err, want)
		}
	}
}

// Two reviews that both cover a PR are a mistake in the repository's rules.
// Picking one by name order would hide it, and the other review might be
// the one that holds the approval.
func TestTwoReviewsThatCoverOnePRAreAnError(t *testing.T) {
	set := []Review{defined("docs", "**/*.md"), defined("adr", "docs/adr/**")}
	_, _, err := Pick(set, []string{"docs/adr/0001.md"})
	if err == nil || !strings.Contains(err.Error(), "adr") || !strings.Contains(err.Error(), "docs") {
		t.Errorf("Pick = %v, want an error that names both reviews", err)
	}
}

func TestPickDoesNotChangeItsArguments(t *testing.T) {
	set := []Review{defined("docs", "**/*.md"), defined("adr", "docs/adr/**")}
	changed := []string{"docs/adr/0001.md", "README.md"}
	before, beforeChanged := slices.Clone(set), slices.Clone(changed)
	_, _, _ = Pick(set, changed)
	if !slices.EqualFunc(set, before, func(a, b Review) bool { return a.Name == b.Name && slices.Equal(a.Paths, b.Paths) }) || !slices.Equal(changed, beforeChanged) {
		t.Errorf("Pick changed its arguments: %v %v", set, changed)
	}
}

// A review that covers only some of a PR's paths does not give its prompt,
// and its verdicts still apply: the code beside a migration must not
// release the migration review's hold on the approval.
func TestAReviewThatCoversPartOfAPRStillNarrowsItsLevel(t *testing.T) {
	request := review.VerdictsRequestChangesOnly
	comment := review.VerdictsCommentOnly
	migration := defined("migration", "**/migrations/**")
	migration.Verdicts = &request
	adr := defined("adr", "docs/adr/**")
	adr.Verdicts = &comment
	docs := defined("docs", "**/*.md", "!docs/adr/**")
	set := []Review{migration, adr, docs}

	level, names := Narrowing(set, []string{"db/migrations/0042.sql", "db/model.go"})
	if level == nil || *level != request || !slices.Equal(names, []string{"migration"}) {
		t.Errorf("a migration with code: %v %q, want request-changes-only by migration", level, names)
	}
	level, names = Narrowing(set, []string{"db/migrations/0042.sql", "docs/adr/0007.md"})
	if level == nil || *level != comment || !slices.Equal(names, []string{"migration", "adr"}) {
		t.Errorf("a migration with an ADR: %v %q, want comment-only by both", level, names)
	}
	if level, names := Narrowing(set, []string{"README.md", "main.go"}); level != nil || names != nil {
		t.Errorf("no review with verdicts covers it: %v %q", level, names)
	}
}
