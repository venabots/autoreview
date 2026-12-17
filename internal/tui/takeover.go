package tui

import (
	"fmt"

	"github.com/venabots/autoreview/internal/engine"
	"github.com/venabots/autoreview/internal/sanitize"
)

func (r reviewRow) fixing() bool {
	return r.fix != nil && !r.fix.State.Settled()
}

func (m Model) takeOverPressed() Model {
	row, ok := m.selectedReview()
	if !ok {
		return m.flashed("select a PR on Review to fix")
	}
	target, why := m.snap.TakeoverTarget(row.pr)
	if why != "" {
		return m.flashed(fmt.Sprintf("not fixing PR #%d: %s", row.pr, sanitize.Line(why)))
	}
	return m.asking(modal{kind: modalTakeOver, target: target})
}

func takeoverText(target engine.TakeOver) modalText {
	return modalText{
		title: fmt.Sprintf("Fix PR #%d?", target.PR),
		body: []said{
			{text: fmt.Sprintf("This can push to @%s's branch %s.", sanitize.Line(target.Author), sanitize.Line(target.Branch))},
			{text: "Fix conflicts, answer comments, and fix CI once."},
		},
		hint: []hint{{"f", "fix and push"}, {"esc", "cancel"}},
	}
}

func (m Model) takeOverConfirmed() Model {
	target := m.modal.target
	m.eng.Do(target)
	return m.closed().flashed(fmt.Sprintf("fixing PR #%d once", target.PR))
}

func canStopFix(job *engine.Job) bool {
	return job != nil && (job.State == engine.JobRunning || (job.Takeover && (job.State == engine.JobQueued || job.State == engine.JobPreparing)))
}
