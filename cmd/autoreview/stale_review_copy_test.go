package main

import (
	"context"
	"testing"

	"github.com/venabots/autoreview/internal/prs"
	"github.com/venabots/autoreview/internal/review"
)

// A repository can add a review while a run watches. A copy that cannot
// read it gets the PR with its approval held, and the log says why. A PR
// that the repository's reviews leave alone is not held.
func TestAReviewThatAStaleCopyCannotReadHoldsTheApproval(t *testing.T) {
	comment := review.VerdictsCommentOnly
	const stale = "the repository says how to review its PRs, but SKILL.md does not know --review-file"
	cases := []struct {
		name   string
		picked review.RepoReview
		held   bool
	}{
		{"the standard review", review.RepoReview{Standard: true}, false},
		{"a named review", review.RepoReview{Name: "adr", File: "/runs/review-adr-1.md"}, true},
		{"the standard review with a REVIEW.md", review.RepoReview{Standard: true, File: "/runs/review-standard-1.md"}, true},
		{"a narrowed standard review", review.RepoReview{Standard: true, Verdicts: &comment, NarrowedBy: []string{"adr"}}, true},
	}
	for _, c := range cases {
		pick := func(context.Context, prs.PR) review.RepoReview { return c.picked }
		got := heldForStaleCopy(pick, stale)(context.Background(), prs.PR{Number: 9})
		if got.Failed() != c.held || c.held && got.Why != stale {
			t.Errorf("%s: %+v, held %v", c.name, got, c.held)
		}
		if got := heldForStaleCopy(pick, "")(context.Background(), prs.PR{Number: 9}); got.Failed() {
			t.Errorf("%s: held with no stale copy: %+v", c.name, got)
		}
	}
}
