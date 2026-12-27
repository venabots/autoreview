package session

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// Found is the session Earlier picked.
type Found struct {
	ID string
	// Older says the ledger has a newer review of the PR that cannot be
	// resumed here: it ran with codex, in another checkout, or its
	// transcript is gone. The person must know they read an older review.
	Older bool
}

// Earlier is the session a person resumes to ask about PR pr when the run
// has no review of it to reopen. recorded is the session of each review
// the ledger holds, newest first, "" for a review with none, and derived
// is the PR's derived id.
//
// The newest review that ran in this checkout wins. The ledger does not
// say which checkout a review ran in, so a newer review that cannot be
// resumed is passed over and said, not taken as a reason to refuse. A
// session that a process holds open is refused, and no older one is
// offered: two agents would write one transcript, and the open one is
// likely the person's own already.
//
// A recorded session must show that it ran here, which madeHere says. The
// derived id does not: the checkout is in its hash.
func Earlier(recorded []string, derived string, pr int, madeHere func(string) bool, probe Probe) (Found, error) {
	for i, id := range recorded {
		if !UUIDShaped(id) {
			continue
		}
		if madeHere(id) || (id == derived && probe.Exists(id)) {
			return resumable(Found{ID: id, Older: i > 0}, pr, probe)
		}
	}
	if !slices.Contains(recorded, derived) && UUIDShaped(derived) && probe.Exists(derived) {
		return resumable(Found{ID: derived, Older: len(recorded) > 0}, pr, probe)
	}
	return Found{}, fmt.Errorf("no review of PR #%d left a claude session in this checkout", pr)
}

func resumable(found Found, pr int, probe Probe) (Found, error) {
	if probe.InUse(found.ID) {
		return Found{}, fmt.Errorf("PR #%d's review session is open in another tab or process", pr)
	}
	return found, nil
}

// MadeIn says the session's transcript is on disk and its agent ran in dir.
//
// A session of another checkout of the same repo is that checkout's
// review. Resumed in this one, its agent would read files that are not the
// ones it reviewed. A transcript that names no directory cannot show that
// it is not, so it does not count.
func (s Store) MadeIn(id, dir string) bool {
	path, ok := s.Transcript(id)
	if !ok {
		return false
	}
	cwd, found := firstCwd(path)
	return found && sameDir(cwd, dir)
}

// firstCwd is the first `cwd` a transcript names. It reads on until one
// does, so a transcript with none is read to its end.
func firstCwd(path string) (string, bool) {
	file, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer func() { _ = file.Close() }()
	reader := bufio.NewReader(file)
	for {
		line, err := reader.ReadBytes('\n')
		var entry struct {
			Cwd string `json:"cwd"`
		}
		if json.Unmarshal(line, &entry) == nil && entry.Cwd != "" {
			return entry.Cwd, true
		}
		if err != nil {
			return "", false
		}
	}
}

// sameDir compares two directories as written, and then where links lead:
// git and Claude Code can each write a path through a link the other
// resolved.
func sameDir(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	realA, errA := filepath.EvalSymlinks(a)
	realB, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && realA == realB
}
