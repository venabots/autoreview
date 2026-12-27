package engine

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/venabots/autoreview/internal/babysit"
	"github.com/venabots/autoreview/internal/prs"
	"github.com/venabots/autoreview/internal/rebase"
	"github.com/venabots/autoreview/internal/review"
	"github.com/venabots/autoreview/internal/task"
	"github.com/venabots/autoreview/internal/worktree"
)

func teammate(g *github, n int) TakeOver {
	g.set(n, func(p *prs.PR) {
		p.Author, p.Branch, p.Engagement = "bob", "bob/work", prs.Seen
	})
	return TakeOver{PR: n, Author: "bob", Branch: "bob/work", Head: "sha1"}
}

func TestAQueuedFixChecksTheBranchOnlyWhenItHasASlot(t *testing.T) {
	for _, action := range []string{"cancel", "new commit", "unchanged", "refresh failed"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				g, f := newGithub(8, 9), &trees{}
				target := teammate(g, 9)
				b := newBench(t, held(setup{list: g.list, deps: f.deps}))
				b.eng.Do(target)
				synctest.Wait()
				if made, _ := f.state(); len(made) != 0 {
					t.Error("reserved a worktree while waiting for a slot")
				}
				switch action {
				case "cancel":
					b.eng.Do(StopJob{PR: 9})
				case "new commit":
					g.set(9, func(p *prs.PR) { p.Head = "sha2" })
				case "refresh failed":
					g.failing(true)
				}
				b.eng.Do(LookNow{})
				synctest.Wait()
				b.reviewer.finish(t, 8, 0, answer(8, "approved"))
				synctest.Wait()
				if started := slices.Contains(b.reviewer.started(), 9); started != (action == "unchanged") {
					t.Errorf("started fix = %v", started)
				}
				if action != "unchanged" && len(b.eng.Snapshot().Tasks) > 0 {
					t.Error("refused fix still active")
				}
				b.eng.Do(Quit{})
				<-b.results
			})
		})
	}
}

func TestTwoPRsCannotFixTheSameBranchAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(8, 9), &trees{}
		first, second := teammate(g, 9), teammate(g, 8)
		g.set(8, func(p *prs.PR) { p.Base = "next" })
		b := newBench(t, held(setup{list: g.list, deps: f.deps, jobs: 2}))
		b.eng.Do(first)
		b.eng.Do(second)
		synctest.Wait()
		if made, _ := f.state(); !slices.Equal(made, []int{9}) || b.eng.Snapshot().NotStarted[8] == "" {
			t.Errorf("worktrees %v, notes %v", made, b.eng.Snapshot().NotStarted)
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestARequestedSecondReviewPreventsAFixFromReplacingIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(8, 9), &trees{}
		target := teammate(g, 9)
		g.set(9, func(p *prs.PR) { p.Engagement = prs.New })
		b := newBench(t, held(setup{list: g.list, deps: f.deps, jobs: 2}))
		b.reviewer.finish(t, 9, 0, answer(9, "commented"))
		synctest.Wait()
		b.eng.Do(ReviewNow{PR: 9})
		b.eng.Do(target)
		synctest.Wait()
		if len(b.eng.Snapshot().Tasks) > 0 {
			t.Error("a fix replaced the next review")
		}
		b.reviewer.finish(t, 8, 0, answer(8, "approved"))
		synctest.Wait()
		if s := b.eng.Snapshot(); s.Pass != 2 || len(s.Jobs) != 1 || s.Jobs[0].PR != 9 {
			t.Error("second review lost")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestAFixCannotReuseTheRiskCheckFromBeforeItsPush(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(9), &trees{remoteHead: "sha2"}
		target := teammate(g, 9)
		b := newBench(t, held(setup{list: g.list, edit: upToMedium, deps: func(d *Deps) {
			f.deps(d)
			d.Risk = func(_ context.Context, p prs.PR) review.RiskCheck {
				if p.Head == "sha1" {
					return review.RiskCheck{Risk: review.RiskLow}
				}
				return review.RiskCheck{Risk: review.RiskHigh}
			}
		}}))
		b.eng.Do(target)
		synctest.Wait()
		g.set(9, func(p *prs.PR) { p.Head = "sha2" })
		b.reviewer.finish(t, 9, 0, "done")
		synctest.Wait()
		if b.eng.Snapshot().Reviews[0].PR.Head != "sha2" {
			t.Error("the old head is still on Review")
		}
		b.eng.Do(ReviewNow{PR: 9})
		synctest.Wait()
		if jobs := b.eng.Snapshot().Jobs; len(jobs) != 1 || jobs[0].MaxRisk != review.RiskNone {
			t.Errorf("stale approval level: %+v", jobs)
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestStoppingAPreparingFixReleasesTheSlotAndTheWorktree(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, hold := newGithub(9, 8), make(chan struct{})
		f := &trees{hold: hold}
		first := teammate(g, 9)
		second := teammate(g, 8)
		second.Branch = "bob/other"
		g.set(8, func(p *prs.PR) { p.Branch = second.Branch })
		b := newBench(t, held(setup{list: g.list, deps: f.deps}))
		b.eng.Do(first)
		b.eng.Do(second)
		synctest.Wait()
		if taskOf(t, b, 9).State != JobPreparing || taskOf(t, b, 8).State != JobQueued {
			t.Error("the fetch did not reserve the slot")
		}
		b.eng.Do(StopJob{PR: 9})
		synctest.Wait()
		close(hold)
		synctest.Wait()
		if got := b.reviewer.started(); !slices.Equal(got, []int{8}) {
			t.Errorf("started %v", got)
		}
		if _, released := f.state(); len(released) != 1 {
			t.Errorf("released %v", released)
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestAReviewCannotUseAListReadBeforeTheFixEnded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(9), &trees{}
		target := teammate(g, 9)
		hold := make(chan struct{})
		reads := 0
		b := newBench(t, held(setup{deps: f.deps, list: func() (prs.Listing, error) {
			rows, err := g.list()
			reads++
			if reads == 2 {
				<-hold
			}
			return rows, err
		}}))
		b.eng.Do(target)
		b.eng.Do(LookNow{})
		synctest.Wait()
		g.set(9, func(p *prs.PR) { p.Head = "sha2" })
		b.reviewer.finish(t, 9, 0, "done")
		synctest.Wait()
		b.eng.Do(ReviewNow{PR: 9})
		synctest.Wait()
		if len(b.eng.Snapshot().Jobs) != 0 {
			t.Error("review used an old list")
		}
		close(hold)
		synctest.Wait()
		if reads != 3 || b.eng.Snapshot().Reviews[0].PR.Head != "sha2" {
			t.Error("no new look after the fix")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestTheOldCommitStaysBlockedUntilThePushIsVisible(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(9), &trees{remoteHead: "sha2"}
		target := teammate(g, 9)
		b := newBench(t, held(setup{deps: f.deps, list: g.list}))
		b.eng.Do(target)
		synctest.Wait()
		b.reviewer.finish(t, 9, 0, "done")
		synctest.Wait()
		b.eng.Do(ReviewNow{PR: 9})
		synctest.Wait()
		stale := b.eng.Snapshot()
		if len(stale.Jobs) > 0 || !stale.FixPending(target.Branch) {
			t.Error("approved an old head")
		}
		g.set(9, func(p *prs.PR) { p.Head = "sha2" })
		b.eng.Do(LookNow{})
		synctest.Wait()
		if b.eng.Snapshot().FixPending(target.Branch) || !stale.FixPending(target.Branch) {
			t.Error("wrong snapshot unblocked")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestARetryStillProtectsTheBranchItReviews(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(9, 8), &trees{}
		target := teammate(g, 9)
		g.set(8, func(p *prs.PR) { p.Branch = target.Branch })
		b := newBench(t, held(withFallback(setup{list: g.list, deps: f.deps, jobs: 2})))
		b.reviewer.finish(t, 8, 10, "usage limit")
		synctest.Wait()
		b.eng.Do(target)
		synctest.Wait()
		if b.job(t, 8).First == nil || len(b.eng.Snapshot().Tasks) != 0 {
			t.Error("the retry left the branch available")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestAnUnknownPushNeedsAnIndependentCheckBeforeApproval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(9), &trees{readFails: true}
		target := teammate(g, 9)
		b := newBench(t, held(setup{list: g.list, deps: f.deps}))
		b.eng.Do(target)
		synctest.Wait()
		b.reviewer.finish(t, 9, 0, "done")
		synctest.Wait()
		if !b.eng.Snapshot().FixPending(target.Branch) {
			t.Error("old commit accepted after failed readback")
		}
		f.mu.Lock()
		f.readFails = false
		f.remoteHead = "sha1"
		f.pushed = "nothing pushed"
		f.mu.Unlock()
		b.eng.Do(LookNow{})
		synctest.Wait()
		if b.eng.Snapshot().FixPending(target.Branch) {
			t.Error("unchanged head was never released")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestACommitMismatchBlocksReviewUntilTheListingCatchesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(9), &trees{}
		target := teammate(g, 9)
		g.set(9, func(p *prs.PR) { p.Head = "old" })
		target.Head = "old"
		b := newBench(t, held(setup{list: g.list, deps: f.deps}))
		b.eng.Do(target)
		synctest.Wait()
		b.eng.Do(ReviewNow{PR: 9})
		synctest.Wait()
		if len(b.reviewer.started()) != 0 {
			t.Error("the previous head authorized a review")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestACancelledFixHoldsItsWorktreeUntilCleanupEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, prep, finish := newGithub(9), make(chan struct{}), make(chan struct{})
		target := teammate(g, 9)
		f := &trees{hold: prep}
		b := newBench(t, held(setup{list: g.list, deps: func(d *Deps) {
			f.deps(d)
			cleanup := d.Finish
			d.Finish = func(ctx context.Context, tree worktree.Prepared) (string, error) { <-finish; return cleanup(ctx, tree) }
		}}))
		b.eng.Do(target)
		synctest.Wait()
		b.eng.Do(StopJob{PR: 9})
		synctest.Wait()
		close(prep)
		synctest.Wait()
		b.eng.Do(target)
		synctest.Wait()
		if made, _ := f.state(); len(made) != 1 {
			t.Error("another fix reused the worktree before cleanup")
		}
		close(finish)
		synctest.Wait()
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestAnUnlistedBranchNeedsVerificationAfterAMaintainPush(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(9), &trees{}
		target := teammate(g, 9)
		partial := true
		b := newBench(t, held(setup{deps: f.deps, list: func() (prs.Listing, error) {
			if partial {
				return prs.Listing{Truncated: true}, nil
			}
			return g.list()
		}}))
		b.eng.Do(RunTask{Request: task.Request{PR: 4, Branch: target.Branch, Kind: task.Fix}})
		synctest.Wait()
		b.reviewer.finish(t, 4, 0, "done")
		synctest.Wait()
		partial = false
		b.eng.Do(LookNow{})
		synctest.Wait()
		if !b.eng.Snapshot().FixPending(target.Branch) {
			t.Error("old commit is available for review")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestAnActiveRebaseCheckPreventsAFixOnTheBranch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f, a := newGithub(9), &trees{}, &asker{wait: time.Minute, state: rebase.Asked}
		target := teammate(g, 9)
		g.set(9, func(p *prs.PR) { p.Author = "dependabot"; p.Base = "main"; p.Conflicts = true; p.Engagement = prs.New })
		b := newBench(t, held(setup{list: g.list, deps: func(d *Deps) { f.deps(d); d.Rebase = a.ask }}))
		synctest.Wait()
		snap := b.eng.Snapshot()
		if len(a.asked()) != 1 {
			t.Fatal("no rebase check")
		}
		if _, why := snap.TakeoverTarget(9); why == "" || !snap.MaintenanceBlocked(4, target.Branch) {
			t.Error("a fix could start while GitHub checks for a rebase request")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if b.eng.Snapshot().MaintenanceBlocked(4, target.Branch) {
			t.Error("the completed check blocked a fix")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestTheFirstFailureOnASharedBranchStillGetsAFix(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, m := &trees{}, &mineList{}
		first, second := threaded(4), threaded(5)
		second.ThreadIDs = nil
		m.set(second, first)
		b := newBench(t, held(setup{deps: m.deps(f), edit: watchedEvery}))
		b.eng.Do(Babysit{Change: babysit.All(true)})
		synctest.Wait()
		b.reviewer.finish(t, 4, 0, "done")
		synctest.Wait()
		second.CI = prs.CIFailing
		m.set(second, first)
		b.eng.Do(LookNow{})
		synctest.Wait()
		if b.eng.Snapshot().Babysit.Fixes(5) != 1 {
			t.Error("first failure went unaddressed")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}
