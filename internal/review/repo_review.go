package review

// ReviewFileFlag is the option that hands the reviewers a repository's own
// review. A copy of a skill that does not name it would review an ADR as
// code, and approve what the repository's review holds for a person.
const ReviewFileFlag = "--review-file"

// RepoReview is the review a repository's own rules give one head of a PR,
// read before its review starts.
//
// The zero value holds the approval: a read that never answered, or failed,
// cannot say which review the repository wants, and the review it would
// have picked might be the one that holds the approval for a person.
type RepoReview struct {
	// Standard says the PR gets the standard review: the repository
	// defines no review, or none covers every path the PR changes.
	Standard bool
	// Name is the review the repository defines for the PR, or "".
	Name string
	// File is where the review's prompt and each REVIEW.md that covers the
	// PR were written for the reviewers, or "". The standard review has one
	// when a REVIEW.md covers the PR.
	File string
	// Verdicts is the level the reviews that cover the PR allow, or nil to
	// keep the run's. A review that covers only some of the PR's paths
	// narrows it too, so the standard review can carry one.
	Verdicts *Verdicts
	// NarrowedBy is the reviews whose verdicts set Verdicts.
	NarrowedBy []string
	// Why is why the read failed, sanitized, or "".
	Why string
}

// Failed says the read could not tell which review the PR gets.
func (r RepoReview) Failed() bool {
	return !r.Standard && r.Name == ""
}

// reviewFileOption is the option a prompt carries for the repository's
// review, or "" when the review is the standard one. A task reviews
// nothing, and gets none.
func reviewFileOption(r Request) string {
	if r.ReviewFile == "" || r.Task != "" {
		return ""
	}
	return ReviewFileFlag + " \"" + r.ReviewFile + "\""
}
