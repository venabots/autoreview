package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/venabots/autoreview/internal/babysit"
	"github.com/venabots/autoreview/internal/mine"
	"github.com/venabots/autoreview/internal/prs"
	"github.com/venabots/autoreview/internal/task"
	"github.com/venabots/autoreview/internal/worktree"
)

// ask sends a command as another process does and waits for its answer.
func ask(t *testing.T, b *bench, c Command) Answer {
	t.Helper()
	answers := make(chan Answer, 1)
	b.eng.Do(Asked{Command: c, Answer: func(a Answer) { answers <- a }})
	answer := <-answers
	synctest.Wait()
	return answer
}

func wantAnswer(t *testing.T, got Answer, done bool, notes ...string) {
	t.Helper()
	if got.Done != done || !slices.Equal(got.Notes, notes) {
		t.Errorf("answer = %v %q, want %v %q", got.Done, got.Notes, done, notes)
	}
}

// kept records what the engine asked to have remembered.
type kept map[int]bool

func (k kept) deps(next func(*Deps)) func(*Deps) {
	return func(d *Deps) {
		next(d)
		d.KeepAutofix = func(pr int, off bool) error {
			k[pr] = off
			return nil
		}
	}
}

func own(n int) mine.PR {
	p := threaded(n)
	p.Branch = "me/work-" + string(rune('a'+n))
	return p
}

func ended(b *bench) {
	b.eng.Do(Quit{})
	<-b.results
}

func TestAutofixOffStopsTheFixThatAutofixStartedAndKeepsTheRest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, k := &mineList{}, kept{}
		m.set(own(4), own(5))
		b := newBench(t, held(setup{jobs: 2, deps: k.deps(m.deps(&trees{})), edit: autofixedEvery}))
		answer := ask(t, b, Babysit{Change: babysit.One(4, false)})
		wantAnswer(t, answer, true, "autofix is off for PR #4", "stopped the task on PR #4")

		if job := taskOf(t, b, 4); job.State != JobFailed || job.Outcome != "stopped" {
			t.Errorf("the fix on #4: %+v, want it stopped", job)
		}
		if job := taskOf(t, b, 5); job.State != JobRunning {
			t.Errorf("the fix on #5 is in state %d, want it running", job.State)
		}
		if off, said := k[4]; !said || !off {
			t.Error("PR #4 was not remembered as off")
		}
		changed := own(4)
		changed.Head, changed.ThreadIDs = "sha2", []string{"t9"}
		m.set(changed, own(5), own(6))
		time.Sleep(2 * time.Minute)
		b.reviewer.finish(t, 5, 0, "done")
		synctest.Wait()
		if got := slices.Sorted(slices.Values(b.reviewer.started())); !slices.Equal(got, []int{4, 5, 6}) {
			t.Errorf("started %v, want #4 left alone and #6, opened later, fixed", got)
		}
		ended(b)
	})
}

func TestAPRTurnedOffInAnEarlierRunIsNotFixedAtTheStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mineList{}
		m.set(own(4), own(5))
		b := newBench(t, held(setup{jobs: 2, deps: m.deps(&trees{}), edit: func(c *Config) {
			autofixedEvery(c)
			c.AutofixOff = []int{4}
		}}))
		if got := b.reviewer.started(); !slices.Equal(got, []int{5}) {
			t.Errorf("started %v, want only #5", got)
		}
		wantAnswer(t, ask(t, b, Babysit{Change: babysit.One(4, true)}), true,
			"autofixing PR #4: it is fixed when it changes and needs work", "autofix: fixing PR #4, which changed and needs work")
		ended(b)
	})
}

func TestAutofixOffLeavesAFixThatAPersonStarted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mineList{}
		m.set(own(4))
		b := newBench(t, held(setup{deps: m.deps(&trees{}), edit: watchedEvery}))
		wantAnswer(t, ask(t, b, FixMine{PR: 4}), true, "fixing PR #4")
		wantAnswer(t, ask(t, b, Babysit{Change: babysit.One(4, false)}), true, "autofix is off for PR #4",
			"a person started the fix on PR #4, so it goes on; autoreview stop 4 stops it")
		if job := taskOf(t, b, 4); job.State != JobRunning {
			t.Errorf("the fix is in state %d, want it running", job.State)
		}
		wantAnswer(t, ask(t, b, StopJob{PR: 4}), true, "stopped the task on PR #4")
		wantAnswer(t, ask(t, b, StopJob{PR: 4}), false, "nothing is running on PR #4")
		ended(b)
	})
}

func TestAutofixOffDropsAFixWhoseWorktreeIsBeingMade(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mineList{}
		m.set(own(4))
		slow := func(d *Deps) {
			m.deps(&trees{})(d)
			d.Prepare = func(ctx context.Context, _ task.Request) (worktree.Prepared, error) {
				<-ctx.Done()
				return worktree.Prepared{}, ctx.Err()
			}
		}
		b := newBench(t, held(setup{deps: slow, edit: autofixedEvery}))
		if job := taskOf(t, b, 4); job.State != JobPreparing {
			t.Fatalf("the fix is in state %d, want its worktree being made", job.State)
		}
		wantAnswer(t, ask(t, b, Babysit{Change: babysit.One(4, false)}), true, "autofix is off for PR #4", "stopped the task on PR #4")
		if s := b.eng.Snapshot(); len(s.Tasks) != 0 || len(b.reviewer.started()) != 0 || s.NotStarted[4] != "" {
			t.Errorf("tasks %+v, started %v, note %q; want nothing left of the fix", s.Tasks, b.reviewer.started(), s.NotStarted[4])
		}
		ended(b)
	})
}

func TestStoppingAFixThatWaitsForASlotGivesItsWorktreeBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, f := &mineList{}, &trees{}
		m.set(own(4), own(5))
		b := newBench(t, held(setup{jobs: 1, deps: m.deps(f), edit: autofixedEvery}))
		waiting := 5
		if taskOf(t, b, 5).State == JobRunning {
			waiting = 4
		}
		if job := taskOf(t, b, waiting); job.State != JobQueued {
			t.Fatalf("the second fix is in state %d, want it queued", job.State)
		}
		if answer := ask(t, b, StopJob{PR: waiting}); !answer.Done || len(answer.Notes) != 2 || !strings.HasPrefix(answer.Notes[1], "autofix is still on for PR #") {
			t.Errorf("answer = %+v, want it stopped and a word that autofix is still on", answer)
		}
		if s := b.eng.Snapshot(); len(s.Tasks) != 1 {
			t.Errorf("%d tasks left, want one", len(s.Tasks))
		}
		ended(b)
	})
}

func TestACommandThatCanDoNothingSaysWhy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mineList{}
		fork := own(5)
		fork.CrossRepo = true
		m.set(own(4), fork)
		b := newBench(t, held(setup{prs: []int{9}, deps: m.deps(&trees{}), edit: watchedEvery}))
		cases := []struct {
			name    string
			command Command
			want    string
		}{
			{"a fix of a PR that is not yours", FixMine{PR: 9}, "PR #9 is not one of your open PRs that the last look found"},
			{"a fix of a fork", FixMine{PR: 5}, babysit.ForkError{PR: 5}.Error()},
			{"autofix on a PR that is not yours", Babysit{Change: babysit.One(9, true)}, "PR #9 is not one of your open PRs that the last look found"},
			{"a review of a PR not on the list", ReviewNow{PR: 77}, "PR #77 is not on the review list"},
			{"a stop with nothing running", StopJob{PR: 77}, "nothing is running on PR #77"},
			{"a command it does not take", LookNow{}, "this run does not take that command"},
		}
		for _, c := range cases {
			if got := ask(t, b, c.command); got.Done || !slices.Equal(got.Notes, []string{c.want}) {
				t.Errorf("%s: %+v, want a refusal that says %q", c.name, got, c.want)
			}
		}
		ended(b)
	})
}

func TestARunWithNoWorktreesRefusesAFixAndAutofix(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t, held(setup{edit: watchedEvery}))
		for _, c := range []Command{FixMine{PR: 4}, Babysit{Change: babysit.All(true)}} {
			wantAnswer(t, ask(t, b, c), false, "only a run with the view open fixes your PRs")
		}
		wantAnswer(t, ask(t, b, Babysit{Change: babysit.One(4, true)}), true,
			"autofix is no longer turned off for PR #4; this run has no view, so it fixes nothing")
		ended(b)
	})
}

func TestAReviewAskedForFromOutsideStartsAndIsStopped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t, held(setup{prs: []int{9}}))
		if job := b.eng.Snapshot().Jobs; len(job) != 0 {
			b.reviewer.finish(t, 9, 0, answer(9, "approve"))
			synctest.Wait()
		}
		if got := ask(t, b, ReviewNow{PR: 9}); !got.Done {
			t.Fatalf("answer = %+v, want the review started", got)
		}
		wantAnswer(t, ask(t, b, ReviewNow{PR: 9}), false, "PR #9 is being reviewed already")
		wantAnswer(t, ask(t, b, StopJob{PR: 9}), true, "stopped the review of PR #9")
		ended(b)
	})
}

func TestAnAutofixChangeThatCannotBeSavedSaysSo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t, held(setup{edit: watchedEvery, deps: func(d *Deps) {
			d.KeepAutofix = func(int, bool) error { return errors.New("disk full") }
		}}))
		wantAnswer(t, ask(t, b, Babysit{Change: babysit.One(4, false)}), true, "autofix is off for PR #4",
			"could not save autofix for PR #4, so the next run will not know: disk full")
		ended(b)
	})
}

func TestAutofixOnForAForkIsRefusedWhileAllAreOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mineList{}
		fork := own(5)
		fork.CrossRepo = true
		m.set(fork)
		b := newBench(t, held(setup{deps: m.deps(&trees{}), edit: autofixedEvery}))
		wantAnswer(t, ask(t, b, Babysit{Change: babysit.One(5, true)}), false, babysit.ForkError{PR: 5}.Error())
		ended(b)
	})
}

func TestACommandReachedAfterItsCallerGaveUpIsDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mineList{}
		m.set(own(4))
		b := newBench(t, held(setup{deps: m.deps(&trees{}), edit: watchedEvery}))
		b.eng.Do(Asked{Command: FixMine{PR: 4}, Until: time.Now().Add(-time.Second), Answer: func(Answer) { t.Error("a late command was answered") }})
		synctest.Wait()
		if got := b.reviewer.started(); len(got) != 0 {
			t.Errorf("started %v, want nothing", got)
		}
		ended(b)
	})
}

func TestAStoppedFixHoldsItsPRUntilItsWorktreeIsGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mineList{}
		m.set(own(4), own(5))
		gone := make(chan struct{})
		slow := func(d *Deps) {
			m.deps(&trees{})(d)
			finish := d.Finish
			d.Finish = func(ctx context.Context, p worktree.Prepared) (string, error) {
				<-gone
				return finish(ctx, p)
			}
		}
		b := newBench(t, held(setup{jobs: 1, deps: slow, edit: autofixedEvery}))
		waiting := 5
		if taskOf(t, b, 5).State == JobRunning {
			waiting = 4
		}
		ask(t, b, Babysit{Change: babysit.One(waiting, false)})
		if got := ask(t, b, FixMine{PR: waiting}); got.Done {
			t.Errorf("a second fix started while the first one's worktree was being removed: %+v", got)
		}
		close(gone)
		synctest.Wait()
		if got := ask(t, b, FixMine{PR: waiting}); !got.Done {
			t.Errorf("answer = %+v, want the fix taken once the worktree is gone", got)
		}
		ended(b)
	})
}

func TestARunOfOnePassRefusesASecondReviewItWouldNotReach(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t, setup{prs: []int{9, 8}, jobs: 2})
		b.reviewer.finish(t, 9, 0, answer(9, "approve"))
		synctest.Wait()
		wantAnswer(t, ask(t, b, ReviewNow{PR: 9}), false, "PR #9 was reviewed in this pass, and the run ends after it")
		b.reviewer.finish(t, 8, 0, answer(8, "approve"))
		<-b.results
	})
}

func TestAPRTurnedOffWhereTheRunCannotHearIsLeftAloneAtTheNextLook(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, off := &mineList{}, atomic.Bool{}
		b := newBench(t, held(setup{edit: autofixedEvery, deps: func(d *Deps) {
			m.deps(&trees{})(d)
			d.AutofixOff = func() ([]int, error) {
				if off.Load() {
					return []int{4}, nil
				}
				return nil, nil
			}
		}}))
		off.Store(true)
		m.set(own(4))
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if got := b.reviewer.started(); len(got) != 0 {
			t.Errorf("started %v, want PR #4 left alone", got)
		}
		ended(b)
	})
}

func TestAReviewAskedForWhileARunOfOnePassWaitsForChecksIsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGithub(9, 8)
		g.set(8, func(p *prs.PR) { p.CI = prs.CIPending })
		b := newBench(t, setup{list: g.list, jobs: 2, edit: func(c *Config) { c.CIWait = time.Hour }})
		wantAnswer(t, ask(t, b, ReviewNow{PR: 8}), false, "the run waits for checks, and then reviews every PR that is ready")
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestAStoppedFixHoldsItsPRWhileItsWorktreeIsBeingMade(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mineList{}
		m.set(own(4))
		made := make(chan struct{})
		slow := func(d *Deps) {
			m.deps(&trees{})(d)
			prepare := d.Prepare
			d.Prepare = func(ctx context.Context, r task.Request) (worktree.Prepared, error) {
				<-made
				return prepare(context.WithoutCancel(ctx), r)
			}
		}
		b := newBench(t, held(setup{deps: slow, edit: autofixedEvery}))
		ask(t, b, StopJob{PR: 4})
		if got := ask(t, b, FixMine{PR: 4}); got.Done {
			t.Errorf("answer = %+v, want the PR still busy", got)
		}
		close(made)
		synctest.Wait()
		if s := b.eng.Snapshot(); len(s.Tasks) != 0 || len(b.reviewer.started()) != 0 {
			t.Errorf("tasks %+v, started %v; want the stopped fix gone", s.Tasks, b.reviewer.started())
		}
		ended(b)
	})
}
