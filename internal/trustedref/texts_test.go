package trustedref

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/venabots/autoreview/internal/repo"
)

const commit = "0123456789abcdef0123456789abcdef01234567"

func answering(out string, err error) Reader {
	return Reader{
		GH:   func(context.Context, ...string) ([]byte, error) { return []byte(out), err },
		Repo: repo.Context{Owner: "acme", Name: "widgets"},
	}
}

func TestTextsAreTheFilesThatAreThereInTheOrderAsked(t *testing.T) {
	r := answering(`{"data":{"repository":{"p0":{"text":"root","isTruncated":false},"p1":null,"p2":{"text":"","isTruncated":false}}}}`, nil)
	got, err := r.Texts(context.Background(), []string{"REVIEW.md", "a/REVIEW.md", "b/REVIEW.md"}, commit)
	want := []Text{{"REVIEW.md", "root"}, {"b/REVIEW.md", ""}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Texts = %v, %v, want %v", got, err, want)
	}
}

// Only GitHub's null says a file is not there. Any other answer that gives
// no text is an error.
func TestAnAnswerWithoutTheTextIsAnErrorAndNotAMissingFile(t *testing.T) {
	cases := []struct {
		name, out string
		err       error
		why       string
	}{
		{"GitHub is down", "", errors.New("gh: HTTP 503"), "503"},
		{"not JSON", "<html>", nil, "reading GitHub's answer"},
		{"no repository", `{"data":{"repository":null}}`, nil, "no answer for REVIEW.md"},
		{"a path left out", `{"data":{"repository":{}}}`, nil, "no answer for REVIEW.md"},
		{"a directory or a submodule", `{"data":{"repository":{"p0":{}}}}`, nil, "not a text file"},
		{"a binary file", `{"data":{"repository":{"p0":{"text":null,"isTruncated":false}}}}`, nil, "not a text file"},
		{"a file cut short", `{"data":{"repository":{"p0":{"text":"a","isTruncated":true}}}}`, nil, "not a text file"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := answering(c.out, c.err).Texts(context.Background(), []string{"REVIEW.md"}, commit)
			if err == nil || !strings.Contains(err.Error(), c.why) {
				t.Errorf("Texts = %v, %v, want an error that says %q", got, err, c.why)
			}
		})
	}
}

// A path is a variable of the query at the commit, never part of the
// query's text, and many paths take few calls.
func TestPathsAreVariablesAtTheCommitAndGoInBatches(t *testing.T) {
	var paths []string
	for i := range textsPerCall + 1 {
		paths = append(paths, fmt.Sprintf(`d%d") { evil }/REVIEW.md`, i))
	}
	calls, asked := 0, []string{}
	r := Reader{Repo: repo.Context{Owner: "acme", Name: "widgets"}, GH: func(_ context.Context, args ...string) ([]byte, error) {
		calls++
		var fields []string
		for i, arg := range args {
			if strings.HasPrefix(arg, "query=") && strings.Contains(arg, "evil") {
				t.Error("a path is in the query's text")
			}
			if name, path, found := strings.Cut(arg, "="+commit+":"); found {
				if args[i-1] != "-f" {
					t.Errorf("%s goes as %s", name, args[i-1])
				}
				asked = append(asked, path)
				fields = append(fields, `"`+name+`":null`)
			}
		}
		return []byte(`{"data":{"repository":{` + strings.Join(fields, ",") + `}}}`), nil
	}}
	if got, err := r.Texts(context.Background(), paths, commit); err != nil || len(got) != 0 {
		t.Errorf("Texts = %v, %v", got, err)
	}
	if calls != 2 || !slices.Equal(asked, paths) {
		t.Errorf("%d calls asked for %d paths, want 2 calls for %d", calls, len(asked), len(paths))
	}
}
