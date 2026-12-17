package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/venabots/autoreview/internal/prs"
	"github.com/venabots/autoreview/internal/queue"
	"github.com/venabots/autoreview/internal/sanitize"
	"github.com/venabots/autoreview/internal/task"
	"github.com/venabots/autoreview/internal/worktree"
)

// TakeOver identifies the branch a person agreed to change. A refresh
// between the two key presses must never redirect a push.
type TakeOver struct {
	PR                   int
	Author, Branch, Head string
}

func (TakeOver) input()   {}
func (TakeOver) command() {}

func (s Snapshot) hasReviewBranch(branch string) bool {
	return branch != "" && slices.ContainsFunc(s.Reviews, func(row queue.Row) bool { return !row.PR.CrossRepo && row.PR.Branch == branch })
}

// AwaitingHead leaves Maintain available after a failed read of unrelated reviews.
func (s Snapshot) AwaitingHead(branch string) bool {
	return s.FixPending(branch) && s.hasReviewBranch(branch)
}

// FixPending blocks review until origin confirms the listed commit.
func (s Snapshot) FixPending(branch string) bool {
	_, stale := s.staleBranches[branch]
	return stale
}

// FixingBranch prevents a second PR on the same branch from starting a review.
func (s Snapshot) FixingBranch(branch string) bool {
	return branch != "" && slices.ContainsFunc(s.Tasks, func(j Job) bool { return j.Branch == branch && !j.State.Settled() })
}

func (s Snapshot) listedTarget(pr int) (TakeOver, string) {
	rows := rowsFor(s.Reviews, []int{pr})
	if s.ListErr != "" || len(rows) == 0 || s.FixPending(rows[0].PR.Branch) {
		return TakeOver{}, "refresh the PR list first"
	}
	p := rows[0].PR
	if p.CrossRepo {
		return TakeOver{}, "the PR is from a fork"
	}
	return TakeOver{PR: pr, Branch: p.Branch, Author: p.Author, Head: p.Head}, ""
}

// TakeoverTarget checks the same restrictions for the confirmation box
// and the engine. A stale list cannot authorize a push.
func (s Snapshot) TakeoverTarget(pr int) (TakeOver, string) {
	p, why := s.listedTarget(pr)
	switch {
	case why != "":
		return TakeOver{}, why
	case s.reservedForResume(pr, p.Branch):
		return TakeOver{}, "a resumed session uses the branch"
	case s.checkingRebase(pr, p.Branch):
		return TakeOver{}, "a rebase check is in progress"
	case s.repeatPending(pr, p.Branch):
		return TakeOver{}, "a repeat review is pending"
	case s.RunDir == "":
		return TakeOver{}, "this run is read-only"
	case s.Refusals[task.Fix] != "":
		return TakeOver{}, s.Refusals[task.Fix]
	case p.Author == "" || strings.EqualFold(p.Author, s.Repo.Me):
		return TakeOver{}, "use Maintain for your own PRs"
	case p.Branch == "" || p.Head == "" || strings.HasPrefix(p.Branch, "-"):
		return TakeOver{}, "the PR branch or commit is missing"
	}
	for _, jobs := range [][]Job{s.Jobs, s.Tasks} {
		for i := range jobs {
			if (jobs[i].PR == pr || jobs[i].Branch == p.Branch) && !jobs[i].State.Settled() {
				return TakeOver{}, "a review or task is still active"
			}
		}
	}
	return p, ""
}

// A review may have started earlier in the same batch, before publish.
func (r run) currentJobs() Snapshot {
	current := r.snap
	current.Jobs, current.Tasks = views(r.jobs), taskViews(r.tasks)
	return current
}

func (s Snapshot) repeatPending(pr int, branch string) bool {
	return slices.ContainsFunc(rowsFor(s.Reviews, s.requested), func(row queue.Row) bool {
		return row.PR.Number == pr || (branch != "" && !row.PR.CrossRepo && row.PR.Branch == branch)
	})
}

func (e *Engine) takeOver(w workers, r run, asked TakeOver) run {
	target, why := r.currentJobs().TakeoverTarget(asked.PR)
	if why == "" && (e.deps.Prepare == nil || e.cfg.Dashp == "") {
		why = "the task runner is unavailable"
	}
	if why == "" && target != asked {
		why = "the PR changed before confirmation"
	}
	if why != "" {
		return e.refuseFix(r, asked.PR, why)
	}
	p := rowsFor(r.snap.Reviews, []int{asked.PR})[0].PR
	return e.requestTask(w, r, task.Request{PR: p.Number, Title: p.Title, Kind: task.Fix, Branch: p.Branch, Author: p.Author, ExpectedHead: p.Head})
}

func (e *Engine) refuseFix(r run, pr int, why string) run {
	note := fmt.Sprintf("not fixing PR #%d: %s", pr, why)
	r.snap.NotStarted = withNote(r.snap.NotStarted, pr, note)
	e.journal(Noted{Text: note})
	return r
}

func (s Snapshot) changedTarget(req task.Request) string {
	target, why := s.listedTarget(req.PR)
	if why != "" {
		return why
	}
	if target.Branch != req.Branch || target.Head != req.ExpectedHead || target.Author != req.Author {
		return "the PR changed, refresh and confirm again"
	}
	return ""
}

func branchBusy(tasks []taskJob, branch string) bool {
	return branch != "" && slices.ContainsFunc(tasks, func(t taskJob) bool { return t.request.Branch == branch && t.live() })
}

func blockedByTask(r run, row queue.Row) bool {
	return liveTask(r.tasks, row.PR.Number) >= 0 || (!row.PR.CrossRepo && (r.snap.FixPending(row.PR.Branch) || branchBusy(r.tasks, row.PR.Branch)))
}

// A pass must not review the branch while a task is about to push to it.
func withoutActiveTasks(r run, rows []queue.Row) []queue.Row {
	if len(r.tasks) == 0 && len(r.snap.staleBranches) == 0 {
		return rows
	}
	return slices.DeleteFunc(slices.Clone(rows), func(row queue.Row) bool { return blockedByTask(r, row) })
}

// A look already in flight can return the old head. Wait for a look that
// started after the fix before using its review permissions again.
func (e *Engine) lookAfterFix(w workers, r run, t taskJob) run {
	branch := t.request.Branch
	stale := maps.Clone(r.snap.staleBranches)
	if stale == nil {
		stale = map[string]bool{}
	}
	stale[branch] = true
	r.snap.staleBranches = stale
	if r.snap.Looking {
		r.refreshAfterFix = true
		return r
	}
	r.refreshOnly = true
	return e.lookNow(w, r)
}

// GitHub can return an old commit even after Git has fetched a newer one.
// Only a matching origin branch can restore review permissions.
func (e *Engine) stillStale(w workers, listing prs.Listing, before map[string]bool) map[string]bool {
	if len(before) == 0 {
		return nil
	}
	list := listing.PRs
	branches := map[string]bool{}
	for _, p := range list {
		if !p.CrossRepo && before[p.Branch] {
			branches[p.Branch] = true
		}
	}
	pending := map[string]bool{}
	if listing.Truncated {
		for branch := range before {
			if !branches[branch] {
				pending[branch] = true
			}
		}
	}
	if len(branches) == 0 {
		return pending
	}
	if e.deps.OriginHeads == nil {
		return before
	}
	heads := e.deps.OriginHeads(w.ctx, slices.Sorted(maps.Keys(branches)))
	for _, p := range list {
		if !p.CrossRepo && branches[p.Branch] && (p.Head == "" || heads[p.Branch] != p.Head) {
			pending[p.Branch] = true
		}
	}
	return pending
}

func (e *Engine) prepareTask(w workers, req task.Request) context.CancelFunc {
	ctx, cancel := context.WithCancel(w.ctx)
	w.group.Go(func() {
		defer cancel()
		tree, err := e.deps.Prepare(ctx, req)
		e.in.put(taskReady{pr: req.PR, tree: tree, err: err})
	})
	return cancel
}

// A confirmed fix reserves a slot before fetching. Start directly in that
// slot so the worktree never waits in a queue after the commit check.
func (e *Engine) takeoverReady(w workers, r run, i int, in taskReady) run {
	t := r.tasks[i]
	why := r.snap.changedTarget(t.request)
	if errors.Is(in.err, worktree.ErrHeadChanged) || (in.err == nil && in.tree.Head != t.request.ExpectedHead) {
		r = e.lookAfterFix(w, r, t)
	}
	switch {
	case (t.stopped || t.dropped || r.snap.Phase == Stopping) && (in.err == nil || errors.Is(in.err, context.Canceled)):
		why = ""
	case in.err != nil:
		why = sanitize.Line(in.err.Error())
	case in.tree.Head != t.request.ExpectedHead:
		why = "the branch changed on origin, refresh and confirm again"
	case why == "":
		t.tree = in.tree
		t.view.Worktree, t.view.Yours = in.tree.Path, in.tree.Borrowed
		return e.fill(w, e.startTask(w, withTask(r, i, t), i))
	}
	if why != "" {
		r = e.refuseFix(r, t.view.PR, why)
	}
	if in.err != nil {
		return e.fill(w, withoutTask(r, i))
	}
	t.tree = in.tree
	return e.fill(w, e.cleanUnstartedTask(w, r, i, t))
}

// Keep the branch reserved until cleanup returns.
func (e *Engine) cleanUnstartedTask(w workers, r run, i int, t taskJob) run {
	t.view.State = JobFinishing
	w.group.Go(func() {
		kept, err := e.deps.Finish(context.Background(), t.tree)
		if err != nil {
			kept = err.Error()
		}
		e.in.put(taskSettled{pr: t.view.PR, neverRan: true, kept: sanitize.Line(kept)})
	})
	return withTask(r, i, t)
}

func (e *Engine) afterCleanup(r run, i int, kept string) run {
	t := r.tasks[i]
	if kept != "" {
		t.view.Kept = kept
		note := fmt.Sprintf("PR #%d kept %s (%s)", t.view.PR, sanitize.Line(t.tree.Path), kept)
		if previous := r.snap.NotStarted[t.view.PR]; previous != "" {
			note = previous + ". " + note
		}
		r.snap.NotStarted = withNote(r.snap.NotStarted, t.view.PR, note)
		e.journal(Noted{Text: note})
	}
	if t.view.Error == "" {
		return withoutTask(r, i)
	}
	t.view.State = JobFailed
	e.journal(JobFinished{Job: t.view})
	return taskEnded(withTask(r, i, t), t.view.PR)
}
