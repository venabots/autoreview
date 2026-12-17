package engine

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/venabots/autoreview/internal/prs"
	"github.com/venabots/autoreview/internal/review"
)

const adrPrompt = "/runs/r1/review-adr-1.md"

func commentOnly() *review.Verdicts {
	level := review.VerdictsCommentOnly
	return &level
}

// The repository's review for a PR reaches its reviewer as --review-file,
// and its level narrows the run's. A PR no review covers gets the standard
// review. A read that failed gives the standard review without the
// approval, and the log says why: the review it could not read might be the
// one that holds the approval.
func TestTheRepositorysReviewReachesTheReviewerAndNarrowsItsLevel(t *testing.T) {
	cases := []struct {
		name    string
		pick    func() review.RepoReview
		inArgv  []string
		outArgv []string
		review  string
		note    string
	}{
		{"the standard review", func() review.RepoReview { return review.RepoReview{Standard: true} },
			nil, []string{"--review-file", "--verdicts"}, "", ""},
		{"a review that keeps the level", func() review.RepoReview { return review.RepoReview{Name: "docs", File: adrPrompt} },
			[]string{`--review-file "` + adrPrompt + `"`}, []string{"--verdicts"}, "docs", ""},
		{"a review that narrows the level", func() review.RepoReview {
			return review.RepoReview{Name: "adr", File: adrPrompt, Verdicts: commentOnly()}
		}, []string{`--verdicts comment-only --review-file "` + adrPrompt + `"`}, nil, "adr", ""},
		{"the standard review that a partial review narrows", func() review.RepoReview {
			return review.RepoReview{Standard: true, Verdicts: commentOnly(), NarrowedBy: []string{"migration"}}
		}, []string{"--verdicts comment-only"}, []string{"--review-file"}, "",
			"PR #9 gets the standard review at comment-only: the migration review covers part of it"},
		{"a review that a partial review narrows", func() review.RepoReview {
			return review.RepoReview{Name: "docs", File: adrPrompt, Verdicts: commentOnly(), NarrowedBy: []string{"migration"}}
		}, []string{"--verdicts comment-only --review-file"}, nil, "docs",
			"PR #9 gets the docs review at comment-only: the migration review covers part of it"},
		{"a review that narrows only itself", func() review.RepoReview {
			return review.RepoReview{Name: "adr", File: adrPrompt, Verdicts: commentOnly(), NarrowedBy: []string{"adr"}}
		}, []string{"--verdicts comment-only"}, nil, "adr", ""},
		{"a failed read", func() review.RepoReview {
			return review.RepoReview{Why: "reading .autoreview/reviews from main: HTTP 503"}
		},
			[]string{"--verdicts request-changes-only"}, []string{"--review-file"}, "",
			"PR #9 waits for a person to approve it: reading its review failed: reading .autoreview/reviews from main: HTTP 503"},
		{"a read that panicked", func() review.RepoReview { panic("boom") },
			[]string{"--verdicts request-changes-only"}, []string{"--review-file"}, "",
			"PR #9 waits for a person to approve it: reading its review failed: the look failed unexpectedly: boom"},
	}
	for _, c := range cases {
		synctest.Test(t, func(t *testing.T) {
			pick := func(context.Context, prs.PR) review.RepoReview { return c.pick() }
			b := newBench(t, setup{list: byAuthor("alice"), deps: func(d *Deps) { d.Review = pick }})
			synctest.Wait()
			argv := strings.Join(b.reviewer.command(t, 9).Args, " ")
			for _, want := range c.inArgv {
				if !strings.Contains(argv, want) {
					t.Errorf("%s: the prompt is %q, want %q", c.name, argv[max(len(argv)-90, 0):], want)
				}
			}
			for _, unwanted := range c.outArgv {
				if strings.Contains(argv, unwanted) {
					t.Errorf("%s: the prompt is %q, want no %q", c.name, argv[max(len(argv)-90, 0):], unwanted)
				}
			}
			if got := b.job(t, 9).Review; got != c.review {
				t.Errorf("%s: the job's review is %q, want %q", c.name, got, c.review)
			}
			held := slices.ContainsFunc(b.notes(), func(n string) bool { return strings.HasPrefix(n, "PR #9 waits") })
			if held != strings.HasPrefix(c.note, "PR #9 waits") || c.note != "" && !slices.Contains(b.notes(), c.note) {
				t.Errorf("%s: notes %q, want %q", c.name, b.notes(), c.note)
			}
			b.reviewer.finish(t, 9, 0, answer(9, "commented"))
			<-b.results
		})
	}
}

// A review that holds the approval also takes away the risk ceiling: a
// ceiling on a review that cannot approve would only confuse the skill.
func TestAReviewThatHoldsTheApprovalDropsTheRiskCeiling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pick := func(context.Context, prs.PR) review.RepoReview {
			return review.RepoReview{Name: "adr", File: adrPrompt, Verdicts: commentOnly()}
		}
		b := newBench(t, setup{list: byAuthor("pm-sam"), edit: upToMedium, deps: func(d *Deps) {
			d.Review = pick
			d.Risk = func(context.Context, prs.PR) review.RiskCheck { return review.RiskCheck{NoScript: true} }
		}})
		synctest.Wait()
		argv := strings.Join(b.reviewer.command(t, 9).Args, " ")
		if strings.Contains(argv, "--max-risk") || !strings.Contains(argv, "--verdicts comment-only") {
			t.Errorf("the prompt is %q", argv[max(len(argv)-90, 0):])
		}
		b.reviewer.finish(t, 9, 0, answer(9, "commented"))
		<-b.results
	})
}

// The look waits for the read, so the review starts with the repository's
// review, never before it.
func TestTheReviewWaitsForTheRepositorysReview(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		pick := func(context.Context, prs.PR) review.RepoReview {
			<-release
			return review.RepoReview{Name: "adr", File: adrPrompt}
		}
		b := newBench(t, setup{list: byAuthor("alice"), deps: func(d *Deps) { d.Review = pick }})
		synctest.Wait()
		if slices.Contains(b.journal(), "start 9") {
			t.Fatal("the review started before its repository's review was read")
		}
		close(release)
		synctest.Wait()
		if argv := strings.Join(b.reviewer.command(t, 9).Args, " "); !strings.Contains(argv, "--review-file") {
			t.Errorf("the prompt is %q", argv[max(len(argv)-90, 0):])
		}
		b.reviewer.finish(t, 9, 0, answer(9, "commented"))
		<-b.results
	})
}

// The review is read once for each head: another look at the same head
// asks GitHub nothing.
func TestTheRepositorysReviewIsReadOnceForEachHead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var asked atomic.Int32
		pick := func(context.Context, prs.PR) review.RepoReview {
			asked.Add(1)
			return review.RepoReview{Standard: true}
		}
		b := newBench(t, held(setup{list: byAuthor("alice"), deps: func(d *Deps) { d.Review = pick }, edit: func(c *Config) { c.Watch = 10 * time.Minute }}))
		synctest.Wait()
		b.reviewer.finish(t, 9, 0, answer(9, "commented"))
		synctest.Wait()
		b.eng.Do(LookNow{})
		synctest.Wait()
		if got := asked.Load(); got != 1 {
			t.Errorf("read %d times for one head, want 1", got)
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}
