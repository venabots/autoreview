package engine

import (
	"fmt"
	"slices"

	"github.com/venabots/autoreview/internal/babysit"
	"github.com/venabots/autoreview/internal/mine"
	"github.com/venabots/autoreview/internal/task"
)

// Asked is a command from somebody who cannot see the view: another
// process. The view refuses a key that can do nothing before it sends
// anything. Another process has no screen to read, so the engine tells it
// what became of the command.
//
// Command is a Babysit, a FixMine, a ReviewNow or a StopJob. Answer is
// called once, on the engine's goroutine, and must not block.
type Asked struct {
	Command Command
	Answer  func(Answer)
}

func (Asked) input()   {}
func (Asked) command() {}

// Answer is what became of a command. Done says the run does what was
// asked. Notes say what it did, or why it did not.
type Answer struct {
	Done  bool
	Notes []string
}

// FixMine fixes one of your PRs once, by its number. It is "f" for a caller
// that does not hold the list the view shows.
type FixMine struct{ PR int }

func (FixMine) input()   {}
func (FixMine) command() {}

func (e *Engine) asked(w workers, r run, in Asked) run {
	if r.snap.Phase == Stopping || r.snap.Phase == Done {
		in.Answer(Answer{Notes: []string{"the run is ending"}})
		return r
	}
	notes := []string{}
	e.overheard = func(note string) { notes = append(notes, note) }
	next, done := e.carryOut(w, r, in.Command)
	e.overheard = nil
	in.Answer(Answer{Done: done, Notes: notes})
	return next
}

func (e *Engine) carryOut(w workers, r run, c Command) (run, bool) {
	switch c := c.(type) {
	case Babysit:
		return e.askedAutofix(w, r, c.Change)
	case FixMine:
		return e.askedFix(w, r, c.PR)
	case ReviewNow:
		return e.askedReview(w, r, c.PR)
	case StopJob:
		return e.askedStop(w, r, c.PR)
	}
	return e.refused(r, "this run does not take that command")
}

func (e *Engine) refused(r run, why string) (run, bool) {
	e.journal(Noted{Text: why})
	return r, false
}

// askedAutofix turns autofix on or off. Off also stops the fix that autofix
// has under way: whoever asks from outside wants the PR left alone now, and
// a fix that runs on would still push to it. A fix a person started is
// theirs, and goes on.
func (e *Engine) askedAutofix(w workers, r run, c babysit.Change) (run, bool) {
	if !c.On {
		return e.stopAutofixes(w, e.setBabysit(w, r, c), c), true
	}
	if e.deps.Prepare == nil {
		return e.refused(r, "only a run with the view open fixes your PRs")
	}
	if c.Scope == babysit.ScopeOne && !r.snap.Babysit.All() {
		if _, why := findMine(r.snap.MineLooked, r.looked, c.PR); why != "" {
			return e.refused(r, why)
		}
	}
	r = e.setBabysit(w, r, c)
	if c.Scope == babysit.ScopeAll {
		return r, r.snap.Babysit.All()
	}
	return r, r.snap.Babysit.Babysat(c.PR)
}

func (e *Engine) stopAutofixes(w workers, r run, c babysit.Change) run {
	for _, t := range r.tasks {
		pr := t.view.PR
		if !t.live() || (c.Scope == babysit.ScopeOne && c.PR != pr) {
			continue
		}
		if t.request.Auto {
			r, _ = e.stopTask(w, r, pr)
			continue
		}
		e.journal(Noted{Text: fmt.Sprintf("a person started the fix on PR #%d, so it goes on; autoreview stop %d stops it", pr, pr)})
	}
	return r
}

func (e *Engine) askedFix(w workers, r run, pr int) (run, bool) {
	found, why := findMine(r.snap.MineLooked, r.snap.Mine, pr)
	switch {
	case e.deps.Prepare == nil:
		return e.refused(r, "only a run with the view open fixes your PRs")
	case why != "":
		return e.refused(r, why)
	case found.CrossRepo:
		return e.refused(r, babysit.ForkError{PR: pr}.Error())
	}
	before := liveTask(r.tasks, pr)
	r = e.requestTask(w, r, task.Request{PR: pr, Kind: task.Fix, Title: found.Title, Branch: found.Branch})
	if before >= 0 || liveTask(r.tasks, pr) < 0 {
		return r, false
	}
	e.journal(Noted{Text: fmt.Sprintf("fixing PR #%d", pr)})
	return r, true
}

func findMine(looked bool, list []mine.PR, pr int) (mine.PR, string) {
	if !looked {
		return mine.PR{}, "your PRs are not read yet; try again in a moment"
	}
	i := slices.IndexFunc(list, func(p mine.PR) bool { return p.Number == pr })
	if i < 0 {
		return mine.PR{}, fmt.Sprintf("PR #%d is not one of your open PRs that the last look found", pr)
	}
	return list[i], ""
}

func (e *Engine) askedReview(w workers, r run, pr int) (run, bool) {
	rows := rowsFor(r.snap.Reviews, []int{pr})
	i := indexOf(r.jobs, pr)
	switch {
	case !r.snap.Looked:
		return e.refused(r, "the review list is not read yet; try again in a moment")
	case len(rows) == 0:
		return e.refused(r, fmt.Sprintf("PR #%d is not on the review list", pr))
	case blockedByTask(r, rows[0]):
		return e.refused(r, fmt.Sprintf("PR #%d waits for the fix on its branch to end", pr))
	case i >= 0 && !r.jobs[i].view.State.Settled() && r.jobs[i].view.State != JobQueued:
		return e.refused(r, fmt.Sprintf("PR #%d is being reviewed already", pr))
	}
	r = e.reviewNow(w, r, pr)
	e.journal(Noted{Text: fmt.Sprintf("PR #%d is reviewed next", pr)})
	return r, true
}

func (e *Engine) askedStop(w workers, r run, pr int) (run, bool) {
	task := liveTask(r.tasks, pr)
	job := indexOf(r.jobs, pr)
	switch {
	case task >= 0 && r.tasks[task].view.State != JobFinishing:
	case task >= 0:
		return e.refused(r, fmt.Sprintf("the task on PR #%d is ending already", pr))
	case job < 0 || r.jobs[job].view.State.Settled():
		return e.refused(r, fmt.Sprintf("nothing is running on PR #%d", pr))
	case r.jobs[job].view.State == JobQueued:
		return e.refused(r, fmt.Sprintf("the review of PR #%d waits for a slot; only a review that runs can be stopped", pr))
	case r.jobs[job].view.State == JobFinishing:
		return e.refused(r, fmt.Sprintf("the review of PR #%d is ending already", pr))
	}
	r = e.stopJob(w, r, pr)
	if found, why := findMine(r.snap.MineLooked, r.looked, pr); why == "" && r.snap.Babysit.Covers(found) {
		e.journal(Noted{Text: fmt.Sprintf("autofix is still on for PR #%d; autoreview autofix off %d turns it off", pr, pr)})
	}
	return r, true
}
