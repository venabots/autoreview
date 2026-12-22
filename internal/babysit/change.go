package babysit

import (
	"fmt"
	"maps"
	"strings"

	"github.com/venabots/autoreview/internal/mine"
)

// Scope is what a change is about: one PR, or every PR of yours.
type Scope int

const (
	// ScopeOne is the "b" key: the selected PR.
	ScopeOne Scope = iota
	// ScopeAll is the "B" key: every PR of yours, PRs opened later included.
	ScopeAll
)

// Change is what the "b" or "B" key asked for. The view sends it and the
// engine applies it, so a press during a look is not lost.
type Change struct {
	Scope Scope
	// PR is the PR that "b" named. It is zero for ScopeAll.
	PR int
	On bool
}

// One is "b": babysit this PR, or stop.
func One(pr int, on bool) Change {
	return Change{Scope: ScopeOne, PR: pr, On: on}
}

// All is "B": babysit every PR of yours, or none.
func All(on bool) Change {
	return Change{Scope: ScopeAll, On: on}
}

// ForkError is the refusal to babysit a PR from a fork. Its branch is not on
// origin, so every fix would be refused and would still count against the
// cap.
type ForkError struct {
	PR int
}

func (e ForkError) Error() string {
	return fmt.Sprintf("PR #%d is from a fork; its branch is not on origin, so nothing can fix it here", e.PR)
}

// Toggle is the change "b" asks for on pr. A fork is refused before anything
// else: with all babysat, "b" on a fork would read as a stop, and turn
// babysitting off for PRs opened later.
func (s State) Toggle(pr mine.PR) (Change, error) {
	if pr.CrossRepo {
		return Change{}, ForkError{PR: pr.Number}
	}
	return One(pr.Number, !s.Covers(pr)), nil
}

// ToggleAll is the change "B" asks for.
func (s State) ToggleAll() Change {
	return All(!s.all)
}

// Apply is the state after c. list is your PRs as the last look found them:
// a fork in it is refused. Turning one PR off while all are babysat keeps
// the rest of them babysat, PRs opened later included.
func (s State) Apply(c Change, list []mine.PR) (State, error) {
	if c.Scope == ScopeAll {
		return s.setAll(c.On), nil
	}
	if c.On && isFork(c.PR, list) {
		return s, ForkError{PR: c.PR}
	}
	if c.On {
		return s.start(c.PR), nil
	}
	return s.stopOne(c.PR), nil
}

// Without is the state with autofix off for each of prs, as an earlier run
// left it.
func (s State) Without(prs []int) State {
	next := s
	for _, pr := range prs {
		next = next.stopOne(pr)
	}
	return next
}

// OffAmong is the PRs in list that a person turned autofix off for.
func (s State) OffAmong(list []mine.PR) []int {
	out := []int{}
	for _, pr := range list {
		if s.off[pr.Number] {
			out = append(out, pr.Number)
		}
	}
	return out
}

// Stop ends all babysitting. It is for turning the looking off: babysitting
// with no looks would say it babysits and never fix.
func (s State) Stop() State {
	return s.setAll(false)
}

func (s State) setAll(on bool) State {
	if !on {
		return State{off: s.off}
	}
	return State{all: true, prs: s.prs, off: s.off, watches: s.watches}
}

func (s State) start(pr int) State {
	next, off := cloneSet(s.prs), cloneSet(s.off)
	next[pr] = true
	delete(off, pr)
	return State{all: s.all, prs: next, off: off, watches: s.watches}
}

func (s State) stopOne(pr int) State {
	next, off := cloneSet(s.prs), cloneSet(s.off)
	delete(next, pr)
	off[pr] = true
	watches := maps.Clone(s.watches)
	delete(watches, pr)
	return State{all: s.all, prs: next, off: off, watches: watches}
}

func isFork(pr int, list []mine.PR) bool {
	for _, p := range list {
		if p.Number == pr {
			return p.CrossRepo
		}
	}
	return false
}

func cloneSet(set map[int]bool) map[int]bool {
	next := maps.Clone(set)
	if next == nil {
		next = map[int]bool{}
	}
	return next
}

// Said is what c does to s, in the words the view flashes and the run log
// keeps. Turning all of list on leaves off the PRs that were turned off by
// name, and "all" with no word of them would read as every one.
func (s State) Said(c Change, list []mine.PR) string {
	off := s.OffAmong(list)
	if c.Scope != ScopeAll || !c.On || len(off) == 0 {
		return c.Said()
	}
	names := make([]string, len(off))
	for i, pr := range off {
		names[i] = fmt.Sprintf("#%d", pr)
	}
	return c.Said() + "; it stays off for " + strings.Join(names, ", ")
}

// Said is what a change does, in the words the view flashes and the run
// log keeps.
func (c Change) Said() string {
	switch {
	case c.Scope == ScopeAll && c.On:
		return "autofixing all your PRs, and any you open: each is fixed when it changes and needs work"
	case c.Scope == ScopeAll:
		return "autofix is off for your PRs"
	case c.On:
		return fmt.Sprintf("autofixing PR #%d: it is fixed when it changes and needs work", c.PR)
	}
	return fmt.Sprintf("autofix is off for PR #%d", c.PR)
}
