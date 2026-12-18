package session

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// Earlier is the session a person resumes to ask about PR pr when the run
// has no review of it to reopen. ids are the PR's review sessions, newest
// first, and probe says which of them belong to this checkout.
//
// An older session is never offered in place of a newer one that a process
// holds open. The person would read a review the PR has moved past, and two
// agents would not write one transcript: the open one is likely the
// person's own already.
func Earlier(ids []string, pr int, probe Probe) (string, error) {
	i := slices.IndexFunc(ids, func(id string) bool { return UUIDShaped(id) && probe.Exists(id) })
	switch {
	case i < 0:
		return "", fmt.Errorf("no review of PR #%d left a session in this checkout", pr)
	case probe.InUse(ids[i]):
		return "", fmt.Errorf("PR #%d's last review session is open in another tab or process", pr)
	}
	return ids[i], nil
}

// cwdLines is how far into a transcript MadeIn looks for its directory.
// The first lines that are not a summary name it.
const cwdLines = 50

// MadeIn says the session's transcript is on disk and its agent ran in dir.
//
// A session of another checkout of the same repo is that checkout's review.
// Resumed in this one, its agent would read files that are not the ones it
// reviewed. A transcript that names no directory is taken: Claude Code does
// not document the field, and a missing one must not hide every review.
func (s Store) MadeIn(id, dir string) bool {
	path, ok := s.Transcript(id)
	if !ok {
		return false
	}
	cwd, found := firstCwd(path)
	return !found || sameDir(cwd, dir)
}

// firstCwd is the first `cwd` a transcript names.
func firstCwd(path string) (string, bool) {
	file, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer func() { _ = file.Close() }()
	reader := bufio.NewReader(file)
	for range cwdLines {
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
	return "", false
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
