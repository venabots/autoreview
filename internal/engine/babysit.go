package engine

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/venabots/autoreview/internal/babysit"
	"github.com/venabots/autoreview/internal/mine"
	"github.com/venabots/autoreview/internal/sanitize"
	"github.com/venabots/autoreview/internal/task"
)

// Babysit turns babysitting on or off: "b" on one of your PRs, "B" on all
// of them. Babysitting does not depend on w: the run looks at your PRs at
// every look, whether it looks for reviews or not.
type Babysit struct{ Change babysit.Change }

func (Babysit) input()   {}
func (Babysit) command() {}

// refusals says why each kind of task cannot run in this run. It is
// worked out once: the skills are looked for on disk.
func (e *Engine) refusals() map[task.Kind]string {
	out := map[task.Kind]string{}
	for _, k := range []task.Kind{task.Fix, task.Conflicts} {
		switch {
		case e.cfg.NoPost:
			out[k] = "--no-post leaves every PR alone"
		case e.deps.TaskRefusal != nil:
			out[k] = e.deps.TaskRefusal(k)
		}
	}
	return out
}

// refusal says why a task of kind k cannot run in this run, or is empty.
func (e *Engine) refusal(k task.Kind) string {
	return e.Snapshot().Refusals[k]
}

// setBabysit applies a change, and says whether it did. Turning babysitting on is refused for any
// reason a fix would be: every look would otherwise start a fix that is
// refused, and say so.
//
// A PR turned on is looked at straight away, from the last look, so a PR
// that needs work now does not wait a whole interval for its first fix.
// It is the last look and not the read that follows a task: that read is
// seconds after a push, before the checks and the merge state are known.
func (e *Engine) setBabysit(w workers, r run, c babysit.Change) (run, bool) {
	if why := e.refusal(task.Fix); c.On && why != "" {
		e.journal(Noted{Text: fmt.Sprintf("not autofixing %s: %s", babysatWhat(c), why)})
		return r, false
	}
	next, err := r.snap.Babysit.Apply(c, r.looked)
	if err != nil {
		e.journal(Noted{Text: sanitize.Line(err.Error())})
		return r, false
	}
	r.snap.Babysit = next
	e.journal(Noted{Text: next.Said(c, r.looked)})
	e.keepAutofix(c)
	if !c.On || !r.snap.MineLooked {
		return r, true
	}
	return e.babysitLook(w, r), true
}

// keepAutofix writes down what a person said about one PR, so the next run
// does not take over a PR that this one was told to leave alone.
func (e *Engine) keepAutofix(c babysit.Change) {
	if c.Scope != babysit.ScopeOne || e.deps.KeepAutofix == nil {
		return
	}
	if err := e.deps.KeepAutofix(c.PR, !c.On); err != nil {
		e.journal(Noted{Text: fmt.Sprintf("could not save autofix for PR #%d, so the next run will not know: %s", c.PR, sanitize.Line(err.Error()))})
	}
}

// autofixAtStart turns autofix on for all your PRs when the run was asked
// to. It takes the path of the "A" key, so a refusal is said in the same
// words. The first look at your PRs then starts the fixes.
func (e *Engine) autofixAtStart(w workers, r run) run {
	if !e.cfg.Autofix {
		return r
	}
	r, _ = e.setBabysit(w, r, babysit.All(true))
	return r
}

func babysatWhat(c babysit.Change) string {
	if c.Scope == babysit.ScopeAll {
		return "your PRs"
	}
	return fmt.Sprintf("PR #%d", c.PR)
}

func (e *Engine) withAutofixOff(r run) run {
	if e.deps.AutofixOff == nil {
		return r
	}
	off, err := e.deps.AutofixOff()
	if err != nil {
		e.journal(Noted{Text: "could not read which PRs have autofix off: " + sanitize.Line(err.Error())})
		return r
	}
	r.snap.Babysit = r.snap.Babysit.Without(off)
	return r
}

// babysitLook starts a fix on each babysat PR that changed and needs work.
// A PR that is approved gets only the fixes the setting allows, and the log
// says so once: a babysat PR with a red build that nothing fixes would otherwise
// look forgotten. It runs only after a look at your PRs that worked: after
// a failed one, the list is the last good one, and a fix that just ended
// would take its state from before the fix.
func (e *Engine) babysitLook(w workers, r run) run {
	if !r.snap.Babysit.Any() || r.snap.Phase == Stopping || r.snap.Phase == Done {
		return r
	}
	busy := r.currentJobs().busyForMaintenance(r.looked, r.deferAutofix)
	r = e.withAutofixOff(r)
	before := r.snap.Babysit
	rules := babysit.Rules{Cap: cmp.Or(e.cfg.AutofixCap, babysit.MaxStreak), OnApproved: e.cfg.AutofixApproved}
	next, due := before.Look(r.looked, busy, rules)
	r.snap.Babysit = next
	for _, pr := range r.looked {
		if next.OnHold(pr.Number, rules.OnApproved) && !before.OnHold(pr.Number, rules.OnApproved) {
			e.journal(Noted{Text: fmt.Sprintf("autofix: PR #%d is approved, so only its %s get a fix until that changes", pr.Number, rules.OnApproved.Fixes())})
		}
	}
	for _, d := range due {
		i := slices.IndexFunc(r.looked, func(p mine.PR) bool { return p.Number == d.PR })
		found := r.looked[i]
		e.journal(Noted{Text: babysitFixing(d)})
		r = e.requestTask(w, r, task.Request{PR: d.PR, Kind: d.Kind, Title: found.Title, Branch: found.Branch, CrossRepo: found.CrossRepo, Auto: true})
	}
	return r
}

func babysitFixing(d babysit.Due) string {
	if d.Kind == task.Conflicts {
		return fmt.Sprintf("autofix: fixing the conflicts on PR #%d, which is approved", d.PR)
	}
	return fmt.Sprintf("autofix: fixing PR #%d, which changed and needs work", d.PR)
}

// taskEnded tells babysitting a task on pr is over, so its own push does
// not read as a change at the next look. Every kind counts, one started by
// hand included: a conflict fix or a comment fix also pushes, and a look
// that took that push for somebody else's would start a full fix straight
// after it.
func taskEnded(r run, pr int) run {
	r.snap.Babysit = r.snap.Babysit.Finished(pr)
	return r
}

// A review and a fix may have different PR numbers on the same branch.
func (s Snapshot) MaintenanceBlocked(pr int, branch string) bool {
	if s.reservedForResume(pr, branch) || s.AwaitingHead(branch) || s.checkingRebase(pr, branch) || s.repeatPending(pr, branch) {
		return true
	}
	for _, j := range s.Jobs {
		if !j.State.Settled() && (j.PR == pr || (branch != "" && j.Branch == branch)) {
			return true
		}
	}
	return slices.ContainsFunc(s.Tasks, func(t Job) bool {
		return !t.State.Settled() && (t.PR == pr || (branch != "" && t.Branch == branch))
	})
}

// BusyForMaintenance keeps the bulk count in sync with the jobs that can start.
func (s Snapshot) BusyForMaintenance(list []mine.PR) func(int) bool {
	return s.busyForMaintenance(list, nil)
}

func (s Snapshot) busyForMaintenance(list []mine.PR, held map[string]bool) func(int) bool {
	busy := map[int]bool{}
	for _, p := range list {
		if held[p.Branch] || s.MaintenanceBlocked(p.Number, p.Branch) {
			busy[p.Number] = true
		}
	}
	return func(pr int) bool { return busy[pr] }
}
