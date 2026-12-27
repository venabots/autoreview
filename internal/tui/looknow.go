package tui

import "github.com/venabots/autoreview/internal/engine"

// Only the engine knows if this read will start reviews or just refresh the lists.
func (m Model) lookingNow() Model {
	m.eng.Do(engine.LookNow{})
	if m.snap.Looking {
		return m.flashed("already reading the PR lists from GitHub")
	}
	return m.flashed("reading the PR lists from GitHub now")
}
