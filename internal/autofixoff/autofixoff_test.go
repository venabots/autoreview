package autofixoff

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func set(t *testing.T, s Store, pr int, off bool) {
	t.Helper()
	if err := s.Set(pr, off); err != nil {
		t.Fatal(err)
	}
}

func list(t *testing.T, s Store) []int {
	t.Helper()
	prs, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	return prs
}

func TestAPRTurnedOffIsRememberedForItsRepositoryOnly(t *testing.T) {
	dir := t.TempDir()
	set(t, In(dir, "Acme", "Widgets"), 12, true)
	set(t, In(dir, "Acme", "Widgets"), 4, true)
	if got := list(t, In(dir, "acme", "widgets")); !slices.Equal(got, []int{4, 12}) {
		t.Errorf("List = %v, want 4 and 12", got)
	}
	if got := list(t, In(dir, "acme", "gears")); len(got) != 0 {
		t.Errorf("another repository has %v", got)
	}
}

func TestTurningAPROnForgetsItAndTwiceIsNoError(t *testing.T) {
	s := In(t.TempDir(), "acme", "widgets")
	set(t, s, 12, true)
	set(t, s, 12, false)
	set(t, s, 12, false)
	if got := list(t, s); len(got) != 0 {
		t.Errorf("List = %v, want none", got)
	}
}

func TestAFileThatIsNoPRNumberIsSkipped(t *testing.T) {
	dir := t.TempDir()
	s := In(dir, "acme", "widgets")
	set(t, s, 12, true)
	if err := os.WriteFile(filepath.Join(dir, "autofix-off", "acme", "widgets", ".DS_Store"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := list(t, s); !slices.Equal(got, []int{12}) {
		t.Errorf("List = %v, want 12", got)
	}
}
