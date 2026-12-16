package engine

import (
	"fmt"
	"slices"
	"strings"

	"github.com/venabots/autoreview/internal/queue"
	"github.com/venabots/autoreview/internal/task"
)

// TakeOver identifies the branch a person agreed to change. A refresh
// between the two key presses must never redirect a push.
type TakeOver struct {
	PR                   int
	Author, Branch, Head string
}

func (TakeOver) input()   {}
func (TakeOver) command() {}

// TakeoverTarget checks the same restrictions for the confirmation box
// and the engine. A stale list cannot authorize a push.
func (s Snapshot) TakeoverTarget(pr int) (TakeOver, string) {
	rows := rowsFor(s.Reviews, []int{pr})
	switch {
	case s.ListErr != "" || len(rows) == 0:
		return TakeOver{}, "refresh the PR list first"
	case s.RunDir == "":
		return TakeOver{}, "this run is read-only"
	case s.Refusals[task.Fix] != "":
		return TakeOver{}, s.Refusals[task.Fix]
	}
	p := rows[0].PR
	switch {
	case p.CrossRepo:
		return TakeOver{}, "the PR is from a fork"
	case p.Author == "" || strings.EqualFold(p.Author, s.Repo.Me):
		return TakeOver{}, "use Maintain for your own PRs"
	case p.Branch == "" || p.Head == "" || strings.HasPrefix(p.Branch, "-"):
		return TakeOver{}, "the PR branch or commit is missing"
	}
	for _, jobs := range [][]Job{s.Jobs, s.Tasks} {
		for i := range jobs {
			if jobs[i].PR == pr && !jobs[i].State.Settled() {
				return TakeOver{}, "a review or task is still active"
			}
		}
	}
	return TakeOver{PR: pr, Branch: p.Branch, Author: p.Author, Head: p.Head}, ""
}

func (e *Engine) takeOver(w workers, r run, asked TakeOver) run {
	// A review may have started earlier in the same batch, before publish.
	current := r.snap
	current.Jobs, current.Tasks = views(r.jobs), taskViews(r.tasks)
	target, why := current.TakeoverTarget(asked.PR)
	if why == "" && (e.deps.Prepare == nil || e.cfg.Dashp == "") {
		why = "the task runner is unavailable"
	}
	if why == "" && target != asked {
		why = "the PR changed before confirmation"
	}
	if why != "" {
		note := fmt.Sprintf("not fixing PR #%d: %s", asked.PR, why)
		r.snap.NotStarted = withNote(r.snap.NotStarted, asked.PR, note)
		e.journal(Noted{Text: note})
		return r
	}
	p := rowsFor(r.snap.Reviews, []int{asked.PR})[0].PR
	return e.requestTask(w, r, task.Request{PR: p.Number, Title: p.Title, Kind: task.Fix, Branch: p.Branch, Author: p.Author, ExpectedHead: p.Head})
}

// A pass must not review the branch while a task is about to push to it.
func withoutActiveTasks(r run, rows []queue.Row) []queue.Row {
	if len(r.tasks) == 0 {
		return rows
	}
	return slices.DeleteFunc(slices.Clone(rows), func(row queue.Row) bool { return liveTask(r.tasks, row.PR.Number) >= 0 })
}
