package babysit

import (
	"slices"
	"testing"

	"github.com/venabots/autoreview/internal/mine"
)

func TestAPRTurnedOffBeforeGitHubListsItIsNotFixedWhenItAppears(t *testing.T) {
	s, _ := everything().Apply(One(12, false), nil)
	s, _ = look(s, pr(4))
	_, due := look(s, pr(4), pr(12))
	wantDue(t, due, nil, "PR #12 turned off before the first look that finds it")
}

func TestAPRTurnedOffStaysOffWhenAllAreTurnedOffAndOn(t *testing.T) {
	list := []mine.PR{pr(4), pr(12)}
	s := everything().Without([]int{12})
	s, _ = s.Apply(All(false), list)
	s, _ = s.Apply(All(true), list)
	if s.Covers(pr(12)) || !s.Covers(pr(4)) {
		t.Errorf("12 covered %v, 4 covered %v; want false, true", s.Covers(pr(12)), s.Covers(pr(4)))
	}
	if got := s.OffAmong(list); !slices.Equal(got, []int{12}) {
		t.Errorf("OffAmong = %v, want PR #12", got)
	}
}

func TestTurningAPROnAgainEndsItsOff(t *testing.T) {
	s, _ := everything().Without([]int{12}).Apply(One(12, true), nil)
	_, due := look(s.Finished(12), pr(12))
	wantDue(t, due, []int{12}, "PR #12 turned off and on again")
}

func TestTurningAPROffDoesNotChangeTheStateBefore(t *testing.T) {
	before := everything().Without([]int{12})
	before.Without([]int{4})
	_, _ = before.Apply(One(12, true), nil)
	if before.Covers(pr(12)) || !before.Covers(pr(4)) {
		t.Error("a method wrote into its receiver's set")
	}
}
