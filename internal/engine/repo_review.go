package engine

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/venabots/autoreview/internal/prs"
	"github.com/venabots/autoreview/internal/review"
)

// reviewAsk is where the read of one head's repository review stands.
type reviewAsk struct {
	head     string
	answered bool
	picked   review.RepoReview
}

// reviewPicked is the repository's review for one head of a PR.
type reviewPicked struct {
	pr     prs.PR
	picked review.RepoReview
}

func (reviewPicked) input() {}

// askReviews reads the repository's review for each PR on the list, once
// for each head. The read is part of the look, as the risk check is: the
// look ends when every read answers, so a pass never starts a review
// without the prompt and the level the repository gives it. A read that
// panics answers as failed, which holds the approval.
func (e *Engine) askReviews(w workers, r run) run {
	if e.deps.Review == nil || !e.cfg.Review || !r.snap.Looked {
		return r
	}
	asks := maps.Clone(r.reviews)
	if asks == nil {
		asks = map[int]reviewAsk{}
	}
	for _, row := range r.snap.Reviews {
		pr := row.PR
		if asks[pr.Number].head == pr.Head {
			continue
		}
		asks[pr.Number] = reviewAsk{head: pr.Head}
		r.pending++
		w.group.Go(func() {
			picked, err := guarded(func() (review.RepoReview, error) { return e.deps.Review(w.ctx, pr), nil })
			if err != nil {
				picked = review.RepoReview{Why: err.Error()}
			}
			e.in.put(reviewPicked{pr: pr, picked: picked})
		})
	}
	r.reviews = asks
	return r
}

// reviewPickedInto keeps an answer. An answer about a head the PR has left
// is dropped: the new head is read at the look that found it.
func reviewPickedInto(r run, in reviewPicked) run {
	if r.reviews[in.pr.Number].head != in.pr.Head {
		return r
	}
	asks := maps.Clone(r.reviews)
	asks[in.pr.Number] = reviewAsk{head: in.pr.Head, answered: true, picked: in.picked}
	r.reviews = asks
	return r
}

// repoReview is the repository's review for the PR's head, and why it
// holds the approval for a person when it does. A read that has not
// answered for this head holds it too: a person can ask for a review
// before the look that reads it ends.
func (e *Engine) repoReview(pr prs.PR, asks map[int]reviewAsk) (review.RepoReview, string, bool) {
	if e.deps.Review == nil {
		return review.RepoReview{Standard: true}, "", false
	}
	ask := asks[pr.Number]
	lead := fmt.Sprintf("PR #%d waits for a person to approve it", pr.Number)
	switch {
	case ask.head != pr.Head || !ask.answered:
		return review.RepoReview{}, lead + ": its review has not been read for this head", true
	case ask.picked.Failed():
		return ask.picked, withWhy(lead+": reading its review failed", ask.picked.Why), true
	}
	return ask.picked, "", false
}

// withRepoReview is the level and ceiling of a review with the
// repository's review applied. A failed read takes the approval away. A
// review's own level narrows the run's, and a level that cannot approve
// has no ceiling.
func withRepoReview(verdicts review.Verdicts, ceiling review.Risk, picked review.RepoReview, held bool) (review.Verdicts, review.Risk) {
	switch {
	case held:
		verdicts = verdicts.WithoutApproval()
	case picked.Verdicts != nil:
		verdicts = verdicts.Narrowed(*picked.Verdicts)
	}
	if !verdicts.Approves() {
		ceiling = review.RiskNone
	}
	return verdicts, ceiling
}

// narrowedNote says why a PR got a narrower level than its own review
// gives, or "": reviews that cover only part of it narrowed the level, and
// a person who sees the review hold back an approval must learn why. A
// level the review did not change gets no note, so the note never blames
// a review for what the person's own settings set.
func narrowedNote(pr int, picked review.RepoReview, held bool, before, after review.Verdicts) string {
	partial := slices.DeleteFunc(slices.Clone(picked.NarrowedBy), func(name string) bool { return name == picked.Name })
	if held || before == after || len(partial) == 0 {
		return ""
	}
	which := "the standard review"
	if picked.Name != "" {
		which = "the " + picked.Name + " review"
	}
	return fmt.Sprintf("PR #%d gets %s at %s: the %s review covers part of it",
		pr, which, after, strings.Join(partial, " and "))
}
