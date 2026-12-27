package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/venabots/autoreview/internal/cli"
	"github.com/venabots/autoreview/internal/engine"
	"github.com/venabots/autoreview/internal/sanitize"
)

// focusOpened opens the one-line editor for the focus in the footer, with
// the focus as it is now. While it is open, every key goes to the editor.
func (m Model) focusOpened() (tea.Model, tea.Cmd) {
	m.editing = true
	m.input.SetValue(m.snap.Focus)
	m.input.CursorEnd()
	return m, m.input.Focus()
}

// typed sends keys to the open editor so they cannot start a review.
func (m Model) typed(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "ctrl+c":
		if m.questionPR != 0 {
			return m.focusClosed().flashed("question canceled"), nil
		}
		return m.focusClosed().flashed("the focus is unchanged"), nil
	case "enter":
		if m.questionPR != 0 {
			return m.questionSubmitted(), nil
		}
		return m.focusApplied(), nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// pasted puts pasted text in the editor. A terminal sends a paste as one
// message of its own, so an editor that took only key presses would drop a
// sentence copied from a ticket with no sign.
func (m Model) pasted(msg tea.PasteMsg) (tea.Model, tea.Cmd) {
	if m.questionPR != 0 {
		msg = tea.PasteMsg{Content: sanitize.Block(msg.Content)}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m Model) focusClosed() Model {
	m.editing = false
	m.questionPR = 0
	m.input.Blur()
	return m
}

// focusApplied sends the new focus to the engine. A blank line clears it.
// Text a prompt cannot carry is refused, and the editor stays open with
// what was typed: the same rule as the flag, so a sentence the flag would
// refuse does not reach a prompt by another door.
func (m Model) focusApplied() Model {
	typed := m.input.Value()
	if isBlank(typed) {
		m.eng.Do(engine.SetFocus{})
		return m.focusClosed().flashed("the reviewers are told nothing in particular")
	}
	focus, err := cli.ParseFocus(typed)
	if err != nil {
		return m.flashed(err.Error())
	}
	m.eng.Do(engine.SetFocus{Text: focus})
	return m.focusClosed().flashed("the reviewers are now told: " + focus)
}

func isBlank(s string) bool {
	for _, r := range s {
		if r != ' ' && r != '\t' {
			return false
		}
	}
	return true
}
