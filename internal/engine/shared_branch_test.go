package engine

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/venabots/autoreview/internal/babysit"
	"github.com/venabots/autoreview/internal/prs"
	"github.com/venabots/autoreview/internal/task"
	"github.com/venabots/autoreview/internal/worktree"
)

func TestMaintainCannotPushToABranchWhileAnotherPRReviewsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(9), &trees{}
		g.set(9, func(p *prs.PR) { p.Branch = "me/work" })
		b := newBench(t, held(setup{list: g.list, deps: f.deps, jobs: 2}))
		b.eng.Do(RunTask{Request: task.Request{PR: 4, Branch: "me/work", Kind: task.Fix}})
		synctest.Wait()
		if len(b.eng.Snapshot().Tasks) > 0 {
			t.Error("started a second job on the reviewed branch")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestAMaintainPushInvalidatesReviewsOfTheSameBranch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(9), &trees{}
		target := teammate(g, 9)
		g.set(9, func(p *prs.PR) { p.Head = "before-fetch" })
		b := newBench(t, held(setup{list: g.list, deps: f.deps}))
		b.eng.Do(RunTask{Request: task.Request{PR: 4, Branch: target.Branch, Kind: task.Fix}})
		synctest.Wait()
		b.reviewer.finish(t, 4, 0, "done")
		synctest.Wait()
		b.eng.Do(ReviewNow{PR: 9})
		synctest.Wait()
		if len(b.eng.Snapshot().Jobs) != 0 {
			t.Error("the old listing authorized a review")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestAConfirmedHeadCanBeUsedAgainAfterAMismatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(9), &trees{pushed: "nothing pushed", remoteHead: "old"}
		target := teammate(g, 9)
		g.set(9, func(p *prs.PR) { p.Head = "old" })
		target.Head = "old"
		b := newBench(t, held(setup{list: g.list, deps: f.deps}))
		b.eng.Do(target)
		synctest.Wait()
		if b.eng.Snapshot().FixPending(target.Branch) {
			t.Error("GitHub confirmed the head but the branch stayed blocked")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestStoppingAPreparingFixCancelsItsFetch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(9), &trees{}
		target := teammate(g, 9)
		release := make(chan struct{})
		stopped := make(chan struct{})
		b := newBench(t, held(setup{list: g.list, deps: func(d *Deps) {
			f.deps(d)
			d.Prepare = func(ctx context.Context, _ task.Request) (worktree.Prepared, error) {
				select {
				case <-ctx.Done():
					close(stopped)
				case <-release:
				}
				return worktree.Prepared{}, context.Canceled
			}
		}}))
		b.eng.Do(target)
		synctest.Wait()
		b.eng.Do(StopJob{PR: 9})
		synctest.Wait()
		select {
		case <-stopped:
		default:
			t.Error("fetch continued after cancellation")
		}
		close(release)
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestACancelledFixReportsTheWorktreeItKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, hold := newGithub(9), make(chan struct{})
		f := &trees{hold: hold, kept: "uncommitted changes"}
		target := teammate(g, 9)
		b := newBench(t, held(setup{list: g.list, deps: f.deps}))
		b.eng.Do(target)
		synctest.Wait()
		b.eng.Do(StopJob{PR: 9})
		synctest.Wait()
		close(hold)
		synctest.Wait()
		if note := b.eng.Snapshot().NotStarted[9]; !strings.Contains(note, f.kept) || !strings.Contains(note, "worktrees/pr-9") {
			t.Errorf("missing cleanup details: %q", note)
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestAPostFixRefreshPreservesTheNextScheduledLook(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(9), &trees{}
		target := teammate(g, 9)
		s := watchRun(g, nil)
		s.deps = f.deps
		b := newBench(t, held(s))
		before := b.eng.Snapshot().NextLookAt
		b.eng.Do(target)
		synctest.Wait()
		time.Sleep(time.Minute)
		b.reviewer.finish(t, 9, 0, "done")
		synctest.Wait()
		if !b.eng.Snapshot().NextLookAt.Equal(before) {
			t.Error("fix delayed the next scheduled review")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestALookThatOverlapsAFixStillReviewsReadyPRs(t *testing.T) {
	for _, during := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			hold := make(chan struct{})
			g, f := newGithub(9, 8), &trees{}
			target := teammate(g, 9)
			g.set(8, seen)
			s := watchRun(g, nil)
			s.deps = f.deps
			reads := 0
			s.list = func() (prs.Listing, error) {
				reads++
				if reads == 2 {
					<-hold
				}
				return g.list()
			}
			b := newBench(t, held(s))
			b.eng.Do(target)
			synctest.Wait()
			g.set(8, updated)
			if during {
				b.eng.Do(LookNow{})
				synctest.Wait()
			}
			b.reviewer.finish(t, 9, 0, "done")
			synctest.Wait()
			if !during {
				b.eng.Do(LookNow{})
				synctest.Wait()
			}
			close(hold)
			synctest.Wait()
			if jobs := b.eng.Snapshot().Jobs; len(jobs) != 1 || jobs[0].PR != 8 {
				t.Errorf("ready PR skipped, look started before fix ended: %t", during)
			}
			b.eng.Do(Quit{})
			<-b.results
		})
	}
}

func TestAnIntermediatePushDoesNotReleaseTheBranch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(9), &trees{}
		target := teammate(g, 9)
		b := newBench(t, held(setup{list: g.list, deps: f.deps}))
		b.eng.Do(target)
		synctest.Wait()
		g.set(9, func(p *prs.PR) { p.Head = "intermediate" })
		b.reviewer.finish(t, 9, 0, "done")
		synctest.Wait()
		if !b.eng.Snapshot().FixPending(target.Branch) {
			t.Error("intermediate head restored approval")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestAFailedMaintainStartHoldsItsBranchThroughCleanup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hold := make(chan struct{})
		f := &trees{}
		b := newBench(t, held(setup{reviewer: &reviewer{refuse: []int{4}}, deps: func(d *Deps) {
			f.deps(d)
			finish := d.Finish
			d.Finish = func(ctx context.Context, p worktree.Prepared) (string, error) {
				<-hold
				return finish(ctx, p)
			}
		}}))
		b.eng.Do(fixOf(4))
		synctest.Wait()
		b.eng.Do(fixOf(5))
		synctest.Wait()
		if made, _ := f.state(); len(made) != 1 {
			t.Errorf("two tasks used one branch: %v", made)
		}
		close(hold)
		synctest.Wait()
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestAStaleGitHubHeadCannotOverrideTheCommitFetchedFromOrigin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(9), &trees{pushed: "nothing pushed"}
		target := teammate(g, 9)
		g.set(9, func(p *prs.PR) { p.Head = "old" })
		target.Head = "old"
		b := newBench(t, held(setup{list: g.list, deps: f.deps}))
		b.eng.Do(target)
		synctest.Wait()
		if !b.eng.Snapshot().FixPending(target.Branch) {
			t.Error("two stale GitHub reads overruled the fetched commit")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func (f *trees) originHeads(_ context.Context, branches []string) map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readFails {
		return nil
	}
	heads := map[string]string{}
	for _, branch := range branches {
		heads[branch] = f.remoteHead
		if f.remoteHead == "" {
			heads[branch] = "sha2"
		}
	}
	return heads
}

func (f *trees) readback(_ context.Context, _ int, before string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readFails {
		return "unknown", false
	}
	if f.remoteHead != "" {
		return task.Pushed(before, f.remoteHead), true
	}
	if f.pushed == "" {
		return "pushed", true
	}
	return f.pushed, true
}

func TestAnOmittedBranchStillNeedsVerificationWhenItReturns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f := newGithub(9), &trees{}
		target := teammate(g, 9)
		count := 0
		b := newBench(t, held(setup{list: func() (prs.Listing, error) {
			count++
			if count == 2 {
				return prs.Listing{Truncated: true}, nil
			}
			return g.list()
		}, deps: f.deps}))
		b.eng.Do(target)
		synctest.Wait()
		b.reviewer.finish(t, 9, 0, "done")
		synctest.Wait()
		b.eng.Do(LookNow{})
		synctest.Wait()
		if !b.eng.Snapshot().FixPending(target.Branch) {
			t.Error("truncated listing cleared the commit check")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestARebaseWaitsForOriginToConfirmTheHead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f, a := newGithub(9), &trees{}, &asker{}
		target := teammate(g, 9)
		target.Author = "dependabot"
		g.set(9, func(p *prs.PR) { p.Author = target.Author; p.Base = "main" })
		b := newBench(t, held(setup{list: g.list, deps: func(d *Deps) { f.deps(d); d.Rebase = a.ask }}))
		b.eng.Do(target)
		synctest.Wait()
		g.set(9, func(p *prs.PR) { p.Conflicts = true; p.Engagement = prs.New })
		b.reviewer.finish(t, 9, 0, "done")
		synctest.Wait()
		if len(a.asked()) != 0 {
			t.Error("asked to rebase an unconfirmed head")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestAReplacementLookStillFixesOtherBranches(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, f, m := newGithub(9), &trees{}, &mineList{}
		target := teammate(g, 9)
		hold := make(chan struct{})
		reads := 0
		b := newBench(t, held(setup{deps: m.deps(f), edit: watchedEvery, list: func() (prs.Listing, error) {
			reads++
			if reads == 2 {
				<-hold
			}
			return g.list()
		}}))
		b.eng.Do(Babysit{Change: babysit.All(true)})
		b.eng.Do(target)
		synctest.Wait()
		b.eng.Do(LookNow{})
		synctest.Wait()
		m.set(threaded(4))
		b.reviewer.finish(t, 9, 0, "done")
		synctest.Wait()
		close(hold)
		synctest.Wait()
		if b.eng.Snapshot().Babysit.Fixes(4) != 1 {
			t.Error("autofix skipped an unrelated branch")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestAPushDoesNotRestartAutofixOnASharedBranch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, m := &trees{pushed: "nothing pushed"}, &mineList{}
		first, second := threaded(4), threaded(5)
		m.set(first, second)
		b := newBench(t, held(setup{deps: m.deps(f), edit: watchedEvery}))
		b.eng.Do(Babysit{Change: babysit.All(true)})
		synctest.Wait()
		for i, n := range []int{4, 5} {
			b.reviewer.finish(t, n, 0, "done")
			synctest.Wait()
			head := []string{"sha2", "sha3"}[i]
			first.Head, second.Head = head, head
			m.set(first, second)
			b.eng.Do(LookNow{})
			synctest.Wait()
		}
		if got := b.reviewer.started(); len(got) != 2 {
			t.Errorf("own push restarted autofix: %v", got)
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}
