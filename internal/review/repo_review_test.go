package review

import "testing"

// The repository's review reaches every skill that reviews, panel-review
// under no-post too: the reviewers look for what the repository's review
// asks whether or not the run posts. A task reviews nothing.
func TestARepositorysReviewIsAnOptionOfEverySkillThatReviews(t *testing.T) {
	const file = "/runs/r1/review-adr-1.md"
	cases := []struct {
		name string
		r    Request
		want string
	}{
		{"the standard review", with(func(r *Request) {}), "/auto-review 9"},
		{"a review", with(func(r *Request) { r.ReviewFile = file }), `/auto-review 9 --review-file "` + file + `"`},
		{"after the ceiling, before the focus", with(func(r *Request) { r.MaxRisk, r.ReviewFile, r.Focus = RiskLow, file, "the decision" }),
			`/auto-review 9 --max-risk low --review-file "` + file + `" --focus "the decision"`},
		{"a recheck", with(func(r *Request) { r.Session.Flag, r.ReviewFile = resume, file }), `/recheck-pr 9 --review-file "` + file + `"`},
		{"no post", with(func(r *Request) { r.NoPost, r.ReviewFile = true, file }), `/panel-review 9 --review-file "` + file + `"`},
		{"a task", with(func(r *Request) { r.Task, r.ReviewFile = "babysit-pr", file }), "/babysit-pr 9"},
	}
	for _, c := range cases {
		if got := Prompt(c.r); got != c.want {
			t.Errorf("%s: Prompt = %q, want %q", c.name, got, c.want)
		}
	}
}

// A read that never answered, or failed, cannot say which review the PR
// gets, so it is neither the standard review nor a named one.
func TestOnlyAReadThatAnsweredSaysWhichReviewThePRGets(t *testing.T) {
	cases := []struct {
		name   string
		r      RepoReview
		failed bool
	}{
		{"no answer", RepoReview{}, true},
		{"a failed read", RepoReview{Why: "GitHub answered 503"}, true},
		{"the standard review", RepoReview{Standard: true}, false},
		{"a named review", RepoReview{Name: "adr", File: "/runs/r1/review-adr-1.md"}, false},
	}
	for _, c := range cases {
		if got := c.r.Failed(); got != c.failed {
			t.Errorf("%s: Failed = %v, want %v", c.name, got, c.failed)
		}
	}
}
