package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/venabots/autoreview/internal/engine"
	"github.com/venabots/autoreview/internal/sanitize"
)

func (m Model) questionOpened() (tea.Model, tea.Cmd) {
	if q := m.snap.Question; q != nil && !q.State.Settled() {
		return m.flashed(fmt.Sprintf("waiting for an answer on PR #%d", q.PR)), nil
	}
	pr, ok := m.selected()
	if !ok {
		return m.flashed("select a PR to ask about"), nil
	}
	m.questionPR = pr
	m.editing = true
	m.input.SetValue("")
	return m, m.input.Focus()
}

// The list can change under the editor. Never send a question about the
// old selection with the diff of the new one.
func (m Model) questionSubmitted() Model {
	if pr, ok := m.selected(); !ok || pr != m.questionPR {
		return m.focusClosed().flashed("selection changed, question canceled")
	}
	text := strings.TrimSpace(sanitize.Line(m.input.Value()))
	if text == "" {
		return m
	}
	m.eng.Do(engine.Ask{PR: m.questionPR, Text: text})
	m.side = sideDetail
	m.pane.GotoTop()
	return m.focusClosed().synced()
}

// Keep the last exchange with its PR, even when the user switches tabs.
func (m Model) withQuestion(key, content string) (string, string) {
	q := m.snap.Question
	if q == nil || m.side != sideDetail || q.PR != m.cursors[m.tab].pr {
		return key, content
	}
	w := max(m.lay.detail.w, 1)
	question := wrapped([]line{note(fmt.Sprintf("PRIVATE QUESTION · #%d", q.PR), headingStyle), note(sanitize.Line(q.Text), plainStyle)}, w)
	answer := "waiting for an answer"
	switch q.State {
	case engine.JobQueued:
		answer = "waiting for a free job slot"
	case engine.JobFailed:
		answer = sanitize.Line(q.Error)
	case engine.JobDone:
		answer = strings.ReplaceAll(sanitize.Block(q.Answer), "\t", "    ")
	}
	return key + "/question", question + "\n\n" + lipgloss.Wrap(answer, w, "") + "\n\n" + content
}
