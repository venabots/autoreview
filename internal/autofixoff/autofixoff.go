// Package autofixoff remembers the PRs a person turned autofix off for.
//
// Autofix is on for all your PRs each time the view opens. A PR turned off
// in memory only would be taken over again by the next view, or by one that
// was not open when the person said no.
//
// Each PR is one empty file, <dir>/<owner>/<name>/<number>. Making or
// removing one file is atomic, so two processes that change two PRs at once
// cannot lose one, and no lock is needed.
package autofixoff

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Store is the PRs of one repository.
type Store struct{ dir string }

// In is the store for one repository, under autoreview's state directory.
// GitHub reads owner and name without case, so the store does too.
func In(stateDir, owner, name string) Store {
	return Store{dir: filepath.Join(stateDir, "autofix-off", strings.ToLower(owner), strings.ToLower(name))}
}

// Set turns autofix off for pr, or takes that back.
func (s Store) Set(pr int, off bool) error {
	path := filepath.Join(s.dir, strconv.Itoa(pr))
	if !off {
		err := os.Remove(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, nil, 0o600)
}

// List is the PRs with autofix off, lowest first.
func (s Store) List() ([]int, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	prs := []int{}
	for _, entry := range entries {
		if pr, err := strconv.Atoi(entry.Name()); err == nil && pr > 0 {
			prs = append(prs, pr)
		}
	}
	slices.Sort(prs)
	return prs, nil
}
