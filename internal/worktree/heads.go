package worktree

import (
	"context"
	"strings"
)

// RemoteHeads checks all pending branches in one request. Missing refs
// and transport errors cannot confirm an old GitHub listing.
func RemoteHeads(ctx context.Context, git Git, root string, branches []string) map[string]string {
	const prefix = "refs/heads/"
	if len(branches) == 0 {
		return nil
	}
	args := []string{"ls-remote", "--refs", "origin"}
	for _, branch := range branches {
		args = append(args, prefix+branch)
	}
	read, cancel := context.WithTimeout(ctx, FetchTimeout)
	defer cancel()
	out, err := git(read, root, args...)
	if err != nil {
		return nil
	}
	heads := map[string]string{}
	for line := range strings.SplitSeq(string(out), "\n") {
		head, ref, ok := strings.Cut(line, "\t")
		if ok && strings.HasPrefix(ref, prefix) {
			heads[strings.TrimPrefix(ref, prefix)] = head
		}
	}
	return heads
}
