package engine

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/venabots/autoreview/internal/babysit"
	"github.com/venabots/autoreview/internal/mine"
	"github.com/venabots/autoreview/internal/prs"
	"github.com/venabots/autoreview/internal/task"
)

// mineList is your PRs as each look finds them, changed by a test between
// looks.
type mineList struct {
	mu   sync.Mutex
	list []mine.PR
	err  error
	// bots is what a read that includes the bots' PRs adds, and reads
	// counts those reads.
	bots  []mine.PR
	reads int
}

func (m *mineList) setBots(list ...mine.PR) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bots = list
}

func (m *mineList) botReads() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reads
}

func (m *mineList) fail(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.err = err
}

func (m *mineList) set(list ...mine.PR) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.list = list
}

func (m *mineList) deps(f *trees) func(*Deps) {
	return func(d *Deps) {
		f.deps(d)
		d.Mine = func(_ context.Context, bots bool) ([]mine.PR, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.err != nil {
				return nil, m.err
			}
			if !bots {
				return slices.Clone(m.list), nil
			}
			m.reads++
			return mine.Ranked(append(slices.Clone(m.list), m.bots...)), nil
		}
	}
}

// threaded is one of your PRs with one open review thread.
func threaded(n int) mine.PR {
	return mine.PR{
		Number: n, Title: "My own work", Branch: "me/work", Head: "sha1", UpdatedAt: "2026-10-07T10:00:00Z",
		Review: mine.ReviewRequired, Merge: mine.MergeClean, CI: prs.CIPassing, ThreadIDs: []string{"t1"},
	}
}

func watchedEvery(c *Config) { c.Watch = time.Minute }

func TestBabysittingFixesAPRThatNeedsWorkAtOnceAndNotAgainUntilItChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, m := &trees{}, &mineList{}
		m.set(threaded(4))
		b := newBench(t, held(setup{deps: m.deps(f), edit: watchedEvery}))
		b.eng.Do(Babysit{Change: babysit.One(4, true)})
		synctest.Wait()

		if !b.eng.Snapshot().Babysit.Babysat(4) {
			t.Error("the snapshot does not say PR #4 is babysat")
		}
		if job := taskOf(t, b, 4); job.Task != task.Fix || job.State != JobRunning {
			t.Fatalf("the fix: %+v", job)
		}
		notes := b.notes()
		for _, want := range []string{
			"autofixing PR #4: it is fixed when it changes and needs work",
			"autofix: fixing PR #4, which changed and needs work",
		} {
			if !slices.Contains(notes, want) {
				t.Errorf("notes = %q, want %q", notes, want)
			}
		}

		b.reviewer.finish(t, 4, 0, "done")
		synctest.Wait()
		m.set(threaded(4))
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		if got := b.reviewer.started(); !slices.Equal(got, []int{4}) {
			t.Errorf("started %v: a PR that did not change was fixed again", got)
		}

		changed := threaded(4)
		changed.Head, changed.ThreadIDs = "sha2", []string{"t1", "t2"}
		m.set(changed)
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := b.reviewer.started(); !slices.Equal(got, []int{4, 4}) {
			t.Errorf("started %v: a PR with a new thread was not fixed", got)
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestBabysittingLeavesAnApprovedPRAloneAndSaysSoOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, m := &trees{}, &mineList{}
		approved := threaded(4)
		approved.Review = mine.ReviewApproved
		m.set(approved)
		b := newBench(t, held(setup{deps: m.deps(f), edit: watchedEvery}))
		b.eng.Do(Babysit{Change: babysit.One(4, true)})
		synctest.Wait()
		time.Sleep(3 * time.Minute)
		synctest.Wait()

		if got := b.reviewer.started(); len(got) != 0 {
			t.Fatalf("started %v: an approved PR was fixed", got)
		}
		if !b.eng.Snapshot().Babysit.OnHold(4, babysit.ApprovedConflicts) {
			t.Error("the snapshot does not say PR #4 is on hold")
		}
		const said = "autofix: PR #4 is approved, so only its conflicts get a fix until that changes"
		if n := len(slices.DeleteFunc(b.notes(), func(note string) bool { return note != said })); n != 1 {
			t.Errorf("the hold was noted %d times in %q, want once", n, b.notes())
		}

		asked := threaded(4)
		asked.Review = mine.ReviewChangesRequested
		m.set(asked)
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := b.reviewer.started(); !slices.Equal(got, []int{4}) {
			t.Errorf("started %v: a PR that lost its approval was not fixed", got)
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestBabysittingFixesOnlyTheConflictsOfAnApprovedPR(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, m := &trees{}, &mineList{}
		approved := threaded(4)
		approved.Review, approved.Merge = mine.ReviewApproved, mine.MergeConflicts
		m.set(approved)
		b := newBench(t, held(setup{deps: m.deps(f), edit: watchedEvery}))
		b.eng.Do(Babysit{Change: babysit.One(4, true)})
		synctest.Wait()

		if job := taskOf(t, b, 4); job.Task != task.Conflicts || job.State != JobRunning {
			t.Fatalf("the task on an approved PR with conflicts: %+v, want a conflict fix", job)
		}
		const said = "autofix: fixing the conflicts on PR #4, which is approved"
		if !slices.Contains(b.notes(), said) {
			t.Errorf("notes = %q, want %q", b.notes(), said)
		}

		b.reviewer.finish(t, 4, 0, "done")
		synctest.Wait()
		merged := approved
		merged.Head, merged.Merge = "sha-merge", mine.MergeClean
		m.set(merged)
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		if got := b.reviewer.started(); !slices.Equal(got, []int{4}) {
			t.Errorf("started %v: the conflict fix's own push was fixed again", got)
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestThePushOfAConflictFixByHandIsNotAChangeOnABabysatPR(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, m := &trees{}, &mineList{}
		m.set(threaded(4))
		b := newBench(t, held(setup{deps: m.deps(f), edit: watchedEvery}))
		b.eng.Do(Babysit{Change: babysit.One(4, true)})
		synctest.Wait()
		b.reviewer.finish(t, 4, 0, "done")
		synctest.Wait()

		b.eng.Do(RunTask{Request: task.Request{PR: 4, Kind: task.Conflicts, Branch: "me/work"}})
		synctest.Wait()
		tasks := b.eng.Snapshot().Tasks
		if job := tasks[len(tasks)-1]; job.Task != task.Conflicts || job.State != JobRunning {
			t.Fatalf("the conflict fix: %+v", job)
		}
		b.reviewer.finish(t, 4, 0, "done")
		synctest.Wait()
		answered := threaded(4)
		answered.Head = "sha-comments"
		m.set(answered)
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		if got := b.reviewer.started(); !slices.Equal(got, []int{4, 4}) {
			t.Errorf("started %v: the conflict fix's own push was fixed again", got)
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

// A push of yours with no new review is a change, and gets a fix while the
// cap allows one. With a cap of 1 the first fix is the last until somebody
// acts.
func TestTheAutofixCapIsTheRunsSetting(t *testing.T) {
	for _, c := range []struct {
		limit int
		want  []int
	}{{0, []int{4, 4}}, {1, []int{4}}} {
		synctest.Test(t, func(t *testing.T) {
			f, m := &trees{}, &mineList{}
			m.set(threaded(4))
			b := newBench(t, held(setup{deps: m.deps(f), edit: func(cfg *Config) {
				watchedEvery(cfg)
				cfg.AutofixCap = c.limit
			}}))
			b.eng.Do(Babysit{Change: babysit.One(4, true)})
			synctest.Wait()
			b.reviewer.finish(t, 4, 0, "done")
			synctest.Wait()
			time.Sleep(time.Minute)
			synctest.Wait()

			pushed := threaded(4)
			pushed.Head = "sha2"
			m.set(pushed)
			time.Sleep(time.Minute)
			synctest.Wait()
			if got := b.reviewer.started(); !slices.Equal(got, c.want) {
				t.Errorf("a cap of %d: started %v, want %v", c.limit, got, c.want)
			}
			b.eng.Do(Quit{})
			<-b.results
		})
	}
}

func TestBabysittingIsRefusedWhereAFixWouldBe(t *testing.T) {
	fork := threaded(4)
	fork.CrossRepo = true
	cases := []struct {
		name string
		edit func(*Config)
		f    *trees
		list []mine.PR
		want string
	}{
		{"under --no-post", func(c *Config) { c.NoPost = true }, &trees{}, []mine.PR{threaded(4)},
			"not autofixing PR #4: --no-post leaves every PR alone"},
		{"when the skill is missing", nil, &trees{missing: "babysit-pr is not installed where claude looks (~/.claude/skills)"}, []mine.PR{threaded(4)},
			"not autofixing PR #4: babysit-pr is not installed where claude looks (~/.claude/skills)"},
		{"for a fork", nil, &trees{}, []mine.PR{fork},
			"PR #4 is from a fork; its branch is not on origin, so nothing can fix it here"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := &mineList{}
				m.set(c.list...)
				b := newBench(t, held(setup{deps: m.deps(c.f), edit: c.edit}))
				b.eng.Do(Babysit{Change: babysit.One(4, true)})
				synctest.Wait()
				if b.eng.Snapshot().Babysit.Any() || len(b.eng.Snapshot().Tasks) != 0 {
					t.Error("a refused change babysat something")
				}
				if !slices.Contains(b.notes(), c.want) {
					t.Errorf("notes = %q, want %q", b.notes(), c.want)
				}
				b.eng.Do(Quit{})
				<-b.results
			})
		})
	}
}

func TestBabysittingAllRefusedNamesNoPR(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mineList{}
		b := newBench(t, held(setup{deps: m.deps(&trees{}), edit: func(c *Config) { c.NoPost = true }}))
		b.eng.Do(Babysit{Change: babysit.All(true)})
		synctest.Wait()
		if !slices.Contains(b.notes(), "not autofixing your PRs: --no-post leaves every PR alone") {
			t.Errorf("notes = %q", b.notes())
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestStoppingBabysittingLeavesARunningFixAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, m := &trees{}, &mineList{}
		m.set(threaded(4))
		b := newBench(t, held(setup{deps: m.deps(f), edit: watchedEvery}))
		b.eng.Do(Babysit{Change: babysit.All(true)})
		synctest.Wait()
		b.eng.Do(Babysit{Change: babysit.All(false)})
		synctest.Wait()
		if b.eng.Snapshot().Babysit.Any() {
			t.Error("B off left something babysat")
		}
		if job := taskOf(t, b, 4); job.State != JobRunning {
			t.Errorf("the fix is in state %d; stopping babysitting stopped it", job.State)
		}
		if !slices.Contains(b.notes(), "autofix is off for your PRs") {
			t.Errorf("notes = %q", b.notes())
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestAFailedReadOfYourPRsIsANoteAndKeepsTheLastList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mineList{}
		m.set(threaded(4))
		b := newBench(t, held(setup{deps: m.deps(&trees{}), edit: watchedEvery}))
		m.fail(errors.New("gh timed out"))
		time.Sleep(time.Minute)
		synctest.Wait()
		snap := b.eng.Snapshot()
		if len(snap.Mine) != 1 || snap.MineErr != "gh timed out" {
			t.Errorf("after a failed read: %d PRs, error %q", len(snap.Mine), snap.MineErr)
		}
		if want := "could not read your PRs (gh timed out); the Maintain tab keeps its last list"; !slices.Contains(b.notes(), want) {
			t.Errorf("notes = %q, want %q", b.notes(), want)
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestABranchUnderReviewFixDoesNotSpendAnAutofixAttempt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, m, f := newGithub(9), &mineList{}, &trees{remoteHead: "sha2"}
		target := teammate(g, 9)
		p := threaded(4)
		p.Branch = target.Branch
		m.set(p)
		b := newBench(t, held(setup{list: g.list, deps: m.deps(f), jobs: 2}))
		b.eng.Do(target)
		synctest.Wait()
		b.eng.Do(Babysit{Change: babysit.All(true)})
		synctest.Wait()
		if b.eng.Snapshot().NotStarted[4] != "" || slices.Contains(b.reviewer.started(), 4) {
			t.Error("autofix ran on a busy branch")
		}
		g.set(9, func(p *prs.PR) { p.Head = "sha2" })
		b.reviewer.finish(t, 9, 0, "done")
		synctest.Wait()
		if slices.Contains(b.reviewer.started(), 4) {
			t.Error("the immediate refresh ran autofix")
		}
		b.eng.Do(LookNow{})
		synctest.Wait()
		if !slices.Contains(b.reviewer.started(), 4) {
			t.Error("autofix lost its attempt")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}
