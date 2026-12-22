package control

import (
	"reflect"
	"testing"
)

func TestEachPRNamedIsOneRequest(t *testing.T) {
	cases := []struct {
		args []string
		want Options
	}{
		{[]string{"autofix", "off", "12", "#13"}, Options{Requests: []Request{{Do: Autofix, PR: 12}, {Do: Autofix, PR: 13}}}},
		{[]string{"autofix", "on", "12"}, Options{Requests: []Request{{Do: Autofix, PR: 12, On: true}}}},
		{[]string{"autofix", "off", "all"}, Options{Requests: []Request{{Do: Autofix}}}},
		{[]string{"stop", "4"}, Options{Requests: []Request{{Do: Stop, PR: 4}}}},
		{[]string{"fix", "4"}, Options{Requests: []Request{{Do: Fix, PR: 4}}}},
		{[]string{"review", "9"}, Options{Requests: []Request{{Do: Review, PR: 9}}}},
		{[]string{"status", "--json"}, Options{Requests: []Request{{Do: Report}}, JSON: true}},
		{[]string{"stop", "--help"}, Options{Help: true}},
	}
	for _, c := range cases {
		got, err := Parse(c.args)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("Parse(%q) = %+v, %v; want %+v", c.args, got, err, c.want)
		}
	}
}

func TestACommandThatNamesNoPRIsRefused(t *testing.T) {
	for _, args := range [][]string{
		{"autofix"}, {"autofix", "12"}, {"autofix", "off"}, {"autofix", "off", "all", "12"}, {"autofix", "off", "0"},
		{"stop"}, {"stop", "all"}, {"fix", "-3"}, {"review", "x"}, {"status", "12"},
	} {
		if got, err := Parse(args); err == nil {
			t.Errorf("Parse(%q) = %+v, want an error", args, got)
		}
	}
}
