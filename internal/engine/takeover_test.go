package engine

import (
	"slices"
	"testing"
	"testing/synctest"

	"github.com/venabots/autoreview/internal/prs"
	"github.com/venabots/autoreview/internal/task"
)

func takeoverSetup(f *trees, pr prs.PR) setup {
	return held(setup{deps: f.deps, jobs: 2, list: func() (prs.Listing, error) {
		return prs.Listing{PRs: []prs.PR{pr}}, nil
	}})
}

func TestTakingOverRunsOneFixAndKeepsTheAuthor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &trees{}
		pr := prs.PR{Number: 9, Branch: "alice/work", Author: "alice", Head: "sha1", Engagement: prs.Seen}
		b := newBench(t, takeoverSetup(f, pr))
		b.eng.Do(TakeOver{PR: 9, Branch: pr.Branch, Head: pr.Head, Author: pr.Author})
		synctest.Wait()
		job := taskOf(t, b, 9)
		if job.Author != "alice" || job.Task != task.Fix || job.State != JobRunning || !slices.Contains(b.reviewer.command(t, 9).Args, "/babysit-pr 9") {
			t.Fatalf("wrong task: %+v", job)
		}
		b.eng.Do(ReviewNow{PR: 9})
		synctest.Wait()
		if len(b.eng.Snapshot().Jobs) != 0 || len(b.reviewer.started()) != 1 {
			t.Fatal("review overlapped a fix")
		}
		b.reviewer.finish(t, 9, 0, "done")
		synctest.Wait()
		if taskOf(t, b, 9).Verdict != "pushed" || len(b.eng.Snapshot().Mine) != 0 {
			t.Fatal("wrong outcome or owner")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}

func TestTakingOverRefusesAnUnsafeOrChangedPR(t *testing.T) {
	for _, test := range []struct {
		name                  string
		fork, running, noPost bool
		head, confirmed       string
	}{
		{"fork", true, false, false, "sha1", "sha1"},
		{"review running", false, true, false, "sha1", "sha1"},
		{"no post", false, false, true, "sha1", "sha1"},
		{"stale confirmation", false, false, false, "sha1", "old"},
		{"new commit on origin", false, false, false, "new", "new"},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := &trees{}
				pr := prs.PR{Number: 9, Branch: "alice/work", Author: "alice", Head: test.head, Engagement: prs.Seen, CrossRepo: test.fork}
				if test.running {
					pr.Engagement = prs.New
					pr.CI = prs.CIPassing
				}
				s := takeoverSetup(f, pr)
				s.edit = func(c *Config) { c.HoldOpen = true; c.NoPost = test.noPost }
				b := newBench(t, s)
				b.eng.Do(TakeOver{PR: 9, Branch: pr.Branch, Head: test.confirmed, Author: pr.Author})
				synctest.Wait()
				if len(b.eng.Snapshot().Tasks) != 0 || b.eng.Snapshot().NotStarted[9] == "" {
					t.Fatal("unsafe task accepted or no reason given")
				}
				if made, released := f.state(); len(made) != len(released) {
					t.Fatal("worktree left behind")
				}
				b.eng.Do(Quit{})
				<-b.results
			})
		})
	}
}

func TestAReviewInTheSameInboxBatchBlocksTakeover(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &trees{}
		pr := prs.PR{Number: 9, Branch: "alice/work", Author: "alice", Head: "sha1", Engagement: prs.Seen}
		b := newBench(t, takeoverSetup(f, pr))
		b.eng.Do(ReviewNow{PR: 9})
		b.eng.Do(TakeOver{PR: 9, Branch: pr.Branch, Head: pr.Head, Author: pr.Author})
		synctest.Wait()
		if len(b.eng.Snapshot().Tasks) > 0 {
			t.Fatal("fix started alongside the review")
		}
		b.eng.Do(Quit{})
		<-b.results
	})
}
