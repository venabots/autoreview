package trustedref

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// textsPerCall is the most files one query asks for. GitHub refuses a query
// that asks for too much at once.
const textsPerCall = 100

// Text is one file that is there at the commit.
type Text struct {
	Path string
	Body string
}

// blob is GitHub's answer for one path: nil when nothing is there, and a
// nil Text for a directory or a binary file.
type blob struct {
	Text        *string `json:"text"`
	IsTruncated bool    `json:"isTruncated"`
}

// Texts reads the paths as the commit has them, and leaves out the ones that
// are not there, in the order it was asked. It asks for many paths in one
// call: a PR can touch hundreds of directories, and a call for each would
// use up GitHub's rate limit. A path that holds something other than text
// is an error, so a file nobody could read is never taken for no file.
func (r Reader) Texts(ctx context.Context, paths []string, commit string) ([]Text, error) {
	var found []Text
	for batch := range slices.Chunk(paths, textsPerCall) {
		texts, err := r.texts(ctx, batch, commit)
		if err != nil {
			return nil, err
		}
		found = append(found, texts...)
	}
	return found, nil
}

func (r Reader) texts(ctx context.Context, paths []string, commit string) ([]Text, error) {
	raw, err := r.GH(ctx, textsArgs(r.Repo.Owner, r.Repo.Name, paths, commit)...)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Data struct {
			Repository map[string]*blob `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return nil, fmt.Errorf("reading GitHub's answer: %w", err)
	}
	var found []Text
	for i, path := range paths {
		got, answered := answer.Data.Repository[alias(i)]
		switch {
		case !answered:
			return nil, errors.New("GitHub gave no answer for " + path)
		case got == nil:
			continue
		case got.Text == nil || got.IsTruncated:
			return nil, errors.New(path + " is not a text file that GitHub gives whole")
		}
		found = append(found, Text{Path: path, Body: *got.Text})
	}
	return found, nil
}

// textsArgs is the gh call that asks for every path. Each path goes as a
// variable and never in the query's own text, and as -f, which takes it as
// it is: -F would read a value that starts with @ from a file.
func textsArgs(owner, name string, paths []string, commit string) []string {
	var params, fields strings.Builder
	args := []string{"api", "graphql", "-f", "owner=" + owner, "-f", "name=" + name}
	for i, path := range paths {
		a := alias(i)
		fmt.Fprintf(&params, ", $%s:String!", a)
		fmt.Fprintf(&fields, " %s: object(expression:$%s) { ... on Blob { text isTruncated } }", a, a)
		args = append(args, "-f", a+"="+commit+":"+path)
	}
	return append(args, "-f", "query=query($owner:String!, $name:String!"+params.String()+
		") { repository(owner:$owner, name:$name) {"+fields.String()+" } }")
}

func alias(i int) string { return fmt.Sprintf("p%d", i) }
