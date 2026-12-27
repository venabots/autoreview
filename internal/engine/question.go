package engine

import (
	"strings"

	"github.com/venabots/autoreview/internal/sanitize"
)

// Ask pins a private question to the PR selected when the editor opened.
type Ask struct {
	PR   int
	Text string
}

func (Ask) input()   {}
func (Ask) command() {}

// Question stays out of the review history, ledger, and GitHub verdicts.
type Question struct {
	Ask
	State  JobState
	Answer string
	Error  string
}

type answered struct{ question Question }

func (answered) input() {}

func (e *Engine) ask(w workers, r run, q Ask) run {
	if r.snap.Phase == Stopping || r.snap.Phase == Done || q.PR <= 0 || strings.TrimSpace(q.Text) == "" {
		return r
	}
	if previous := r.snap.Question; previous != nil && !previous.State.Settled() {
		return r
	}
	if e.deps.Answer == nil {
		r.snap.Question = &Question{Ask: q, State: JobFailed, Error: "questions need the built-in reviewer"}
		return r
	}
	r.snap.Question = &Question{Ask: q, State: JobQueued}
	return e.startQuestion(w, r)
}

// One question uses one slot, even while it waits for the diff. A second
// question cannot overwrite an answer that has not arrived.
func (e *Engine) startQuestion(w workers, r run) run {
	q := r.snap.Question
	if q == nil || q.State != JobQueued || busySlots(r) >= max(e.cfg.Jobs, 1) {
		return r
	}
	running := Question{Ask: q.Ask, State: JobRunning}
	r.snap.Question = &running
	w.group.Go(func() {
		answer, err := e.deps.Answer(w.ctx, q.Ask)
		result := Question{Ask: q.Ask, State: JobDone, Answer: sanitize.Block(answer)}
		if err != nil {
			result = Question{Ask: q.Ask, State: JobFailed, Error: sanitize.Line(err.Error())}
		}
		e.in.put(answered{question: result})
	})
	return r
}
