package words

import "testing"

func TestARepositorysReviewIsNamedAndTheStandardOneIsNot(t *testing.T) {
	if got := RepoReview("adr"); got != "adr review" {
		t.Errorf("RepoReview(adr) = %q", got)
	}
	if got := RepoReview(""); got != "" {
		t.Errorf("RepoReview() = %q, want nothing", got)
	}
}
