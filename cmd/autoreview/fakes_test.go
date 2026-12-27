package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestMain lets the test binary stand in for the programs autoreview runs.
// A test links the binary into a directory under each name and puts that
// directory first on PATH. The code under test then starts a real process
// with a real argv, and no fake script has to be kept in step with it.
func TestMain(m *testing.M) {
	name := filepath.Base(os.Args[0])
	if isFake(name) && len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Printf("%s fake\n", name)
		os.Exit(0)
	}
	switch name {
	case "gh":
		os.Exit(fakeGh(os.Args[1:]))
	case "dash-p":
		if isPanelCall(os.Args[1:]) {
			os.Exit(fakePanelist(os.Args[1:]))
		}
		os.Exit(fakeDashp(os.Args[1:]))
	case "claude", "codex", "opencode":
		// Only looked for on PATH. A run that starts one has a bug.
		os.Exit(99)
	}
	os.Exit(m.Run())
}

// isFake says the test binary is running as one of the programs it fakes.
// Each one answers --version, which autoreview doctor asks of all of them.
func isFake(name string) bool {
	return slices.Contains([]string{"gh", "dash-p", "claude", "codex", "opencode"}, name)
}

// fakeGh answers the calls autoreview makes, from the files in
// $FAKE_GH_DIR. A call it does not know fails loudly: a new gh call needs
// an answer here before its test can pass.
func fakeGh(args []string) int {
	dir := os.Getenv("FAKE_GH_DIR")
	joined := strings.Join(args, " ")
	switch {
	case joined == "repo view --json owner,name":
		return serve(dir, "repo.json")
	case joined == "api user --jq .login":
		fmt.Println(os.Getenv("FAKE_GH_LOGIN"))
		return 0
	case strings.HasPrefix(joined, "api graphql ") && strings.Contains(joined, "author:app/dependabot"):
		return serve(dir, "bots.json")
	case strings.HasPrefix(joined, "api graphql ") && strings.Contains(joined, "search("):
		return serve(dir, "mine.json")
	case strings.HasPrefix(joined, "api graphql ") && strings.Contains(joined, "... on Blob"):
		return textsAt(dir, args)
	case strings.HasPrefix(joined, "api graphql ") && strings.Contains(joined, "target { oid }"):
		// The default branch, which the risk check reads its files at.
		fmt.Printf(`{"data":{"repository":{"defaultBranchRef":{"name":"main","target":{"oid":%q}}}}}`+"\n", fakeTrustedCommit)
		return 0
	case strings.HasPrefix(joined, "api graphql -F owner=acme -F name=widgets "):
		return serve(dir, "prs.json")
	case strings.HasPrefix(joined, "api repos/acme/widgets/issues/") && strings.Contains(joined, "/reactions"):
		return react(args)
	case strings.HasPrefix(joined, "api repos/acme/widgets/compare/"):
		// A failing Dependabot PR is behind its base.
		fmt.Println("3")
		return 0
	case strings.HasPrefix(joined, "api --paginate repos/acme/widgets/issues/") && strings.Contains(joined, "/comments"):
		// The comments that ask Dependabot to rebase, as login and date:
		// none unless the test wrote them.
		if _, err := os.Stat(filepath.Join(dir, "rebase-asks.tsv")); err == nil {
			return serve(dir, "rebase-asks.tsv")
		}
		return 0
	case strings.HasPrefix(joined, "api --method POST repos/acme/widgets/issues/") && strings.HasSuffix(joined, "/comments -f body=@dependabot rebase --silent"):
		appendLine(filepath.Join(dir, "posted.log"), joined)
		return 0
	case strings.HasPrefix(joined, "api --method GET -H Accept: application/vnd.github.raw repos/acme/widgets/contents/"):
		return fileAt(dir, args)
	case strings.HasPrefix(joined, "api --method GET repos/acme/widgets/contents/"):
		return dirAt(dir, args)
	case strings.HasPrefix(joined, "api --paginate repos/acme/widgets/pulls/") && strings.Contains(joined, "/files?"):
		// The PR's changed files, as tab-separated name and old name: none
		// unless the test wrote them.
		if pr := firstNumber.FindString(args[2]); pr != "" {
			if _, err := os.Stat(filepath.Join(dir, "files-"+pr+".tsv")); err == nil {
				return serve(dir, "files-"+pr+".tsv")
			}
		}
		return 0
	case len(args) == 6 && joined == "pr diff "+args[2]+" --repo acme/widgets --color=never":
		fmt.Println("diff --git a/cache.go b/cache.go\n+retry()")
		return 0
	case len(args) == 7 && joined == "pr view "+args[2]+" --repo acme/widgets --json latestReviews":
		fmt.Println(latestReviews(args[2]))
		return 0
	case len(args) == 9 && joined == "pr view "+args[2]+" --repo acme/widgets --json headRefOid --jq .headRefOid":
		// A task's PR has moved on from the commit its worktree was made
		// at: the task pushed.
		fmt.Println("0000000000000000000000000000000000000042")
		return 0
	}
	fmt.Fprintf(os.Stderr, "fake gh: unhandled: %s\n", firstChars(joined, 80))
	return 1
}

// fakeTrustedCommit is the commit the fake GitHub's default branch is at.
const fakeTrustedCommit = "0123456789abcdef0123456789abcdef01234567"

// fileAt is a file of the repository as one ref has it: the one the test
// wrote under $FAKE_GH_DIR/at/<ref>, or GitHub's 404.
func fileAt(dir string, args []string) int {
	path := strings.TrimPrefix(args[5], "repos/acme/widgets/contents/")
	ref := ""
	if len(args) == 8 && args[6] == "-f" {
		ref = strings.TrimPrefix(args[7], "ref=")
	}
	file := filepath.Join("at", ref, path)
	if _, err := os.Stat(filepath.Join(dir, file)); ref == "" || err != nil {
		fmt.Fprintln(os.Stderr, "gh: Not Found (HTTP 404)")
		return 1
	}
	return serve(dir, file)
}

// textsAt is many files of the repository in one answer, each asked for as
// alias=ref:path: the text the test wrote under $FAKE_GH_DIR/at/<ref>, or
// GitHub's null.
func textsAt(dir string, args []string) int {
	found := map[string]any{}
	for _, arg := range args {
		alias, expression, _ := strings.Cut(arg, "=")
		ref, path, isPath := strings.Cut(expression, ":")
		if !isPath || alias == "query" {
			continue
		}
		found[alias] = nil
		if raw, err := os.ReadFile(filepath.Join(dir, "at", ref, path)); err == nil {
			found[alias] = map[string]any{"text": string(raw), "isTruncated": false}
		}
	}
	out, err := json.Marshal(map[string]any{"data": map[string]any{"repository": found}})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println(string(out))
	return 0
}

// dirAt is a directory of the repository as one ref has it, one entry to a
// line as name and type: the one the test wrote under
// $FAKE_GH_DIR/at/<ref>, or GitHub's 404.
func dirAt(dir string, args []string) int {
	if os.Getenv("FAKE_GH_DIRS_DOWN") != "" {
		fmt.Fprintln(os.Stderr, "gh: Server Error (HTTP 503)")
		return 1
	}
	path := strings.TrimPrefix(args[3], "repos/acme/widgets/contents/")
	ref := ""
	if len(args) >= 6 && args[4] == "-f" {
		ref = strings.TrimPrefix(args[5], "ref=")
	}
	entries, err := os.ReadDir(filepath.Join(dir, "at", ref, path))
	if ref == "" || err != nil {
		fmt.Fprintln(os.Stderr, "gh: Not Found (HTTP 404)")
		return 1
	}
	for _, entry := range entries {
		kind := "file"
		if entry.IsDir() {
			kind = "dir"
		}
		fmt.Printf("%s\t%s\n", entry.Name(), kind)
	}
	return 0
}

// latestReviews is what GitHub says landed on a PR: the review named for it
// in $FAKE_GH_REVIEWS ("9:APPROVED 8:COMMENTED"), submitted now, or none.
func latestReviews(pr string) string {
	for _, entry := range strings.Fields(os.Getenv("FAKE_GH_REVIEWS")) {
		if number, state, ok := strings.Cut(entry, ":"); ok && number == pr {
			return fmt.Sprintf(`{"latestReviews":[{"author":{"login":%q},"state":%q,"submittedAt":%q}]}`,
				os.Getenv("FAKE_GH_LOGIN"), state, time.Now().UTC().Format(time.RFC3339))
		}
	}
	return `{"latestReviews":[]}`
}

func serve(dir, name string) int {
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		fmt.Fprintf(os.Stderr, "fake gh: %v\n", err)
		return 1
	}
	_, _ = os.Stdout.Write(raw)
	return 0
}

func firstChars(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

var firstNumber = regexp.MustCompile(`[0-9]+`)

// fakeDashp is a review that takes no time. It logs its argv on one line,
// writes the meta file dash-p writes, and prints dash-p's envelope.
//
//   - $FAKE_DASHP_FAIL lists the PRs whose review fails with exit 10: "9",
//     or "9:claude" to fail only under that agent.
//   - $FAKE_DASHP_DECISION is the decision in the trailer (commented).
//   - $FAKE_DASHP_NO_TRAILER lists the PRs whose review has no trailer.
//   - $FAKE_DASHP_SLEEP is how many seconds the review takes. The sandbox
//     sets it, so a person can watch a review run.
//   - $FAKE_DASHP_HANG names a file. The review writes its pid there and
//     then hangs for a minute.
//   - $FAKE_DASHP_ENV names a file. The review adds the environment it was
//     started with there, one variable to a line.
func fakeDashp(args []string) int {
	prompt := args[len(args)-1]
	pr := firstNumber.FindString(prompt)
	if log := os.Getenv("FAKE_DASHP_LOG"); log != "" {
		f, err := os.OpenFile(log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err == nil {
			_, _ = fmt.Fprintln(f, strings.ReplaceAll(strings.Join(args, " "), "\n", "\\n"))
			_ = f.Close()
		}
	}
	if envFile := os.Getenv("FAKE_DASHP_ENV"); envFile != "" {
		appendLine(envFile, strings.Join(os.Environ(), "\n"))
	}
	if found := os.Getenv("FAKE_DASHP_PURGE_SKILLS"); found != "" {
		purgeSkills(args, pr, found)
	}
	session := "00000000-0000-5000-a000-" + fmt.Sprintf("%012s", pr)
	for i, arg := range args {
		if (arg == "--session-id" || arg == "--resume") && i+1 < len(args) {
			session = args[i+1]
		}
	}
	if pidFile := os.Getenv("FAKE_DASHP_HANG"); pidFile != "" {
		// A review that never ends by itself. It says who it is, so a test
		// can see that a stop reached it.
		_ = os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0o600)
		time.Sleep(time.Minute)
	}
	if seconds, err := strconv.Atoi(os.Getenv("FAKE_DASHP_SLEEP")); err == nil {
		// A review that takes a while says what it is doing, the way a real
		// one does: in its session's transcript.
		say := transcriptWriter(args)
		say(`{"type":"text","text":"Reading the diff."}`)
		time.Sleep(time.Duration(seconds) * time.Second / 2)
		say(`{"type":"tool_use","name":"Bash","input":{"description":"Run the test suite","command":"go test ./..."}}`)
		time.Sleep(time.Duration(seconds) * time.Second / 2)
	}
	failing := strings.Fields(os.Getenv("FAKE_DASHP_FAIL"))
	failed := slices.Contains(failing, pr) || slices.Contains(failing, pr+":"+harnessOf(args))
	for i, arg := range args {
		if arg == "--meta-file" && i+1 < len(args) {
			meta := fmt.Sprintf(`{"session_id":%q,"total_cost_usd":0.42,"model_resolved":"claude-fable-5"}`, session)
			_ = os.WriteFile(args[i+1], []byte(meta), 0o600)
		}
	}
	if failed {
		printAnswer("You've hit your session limit · resets 12pm")
		return 10
	}
	said := "Reviewed PR " + pr + ".\n\n### should-fix\n\n- [MEDIUM] src/pay.rs:88 — a retried checkout charges the card twice\n  Flagged by: codex (gpt-5.5)"
	if !slices.Contains(strings.Fields(os.Getenv("FAKE_DASHP_NO_TRAILER")), pr) {
		said += "\n\n```autoreview\n" + trailer() + "\n```"
	}
	printAnswer(said)
	return 0
}

// purgeSkills notes in the file log how many staged skills this review was
// handed, then deletes their SKILL.md files, as macOS does to what sits in
// its temp directory for three days. With no staged directory it touches
// nothing: a bare glob would match the repo's own skills.
func purgeSkills(args []string, pr, log string) {
	dir := ""
	for _, arg := range args {
		if value, ok := strings.CutPrefix(arg, "--add-dir="); ok {
			dir = value
		}
	}
	manifests := []string{}
	if dir != "" {
		manifests, _ = filepath.Glob(filepath.Join(dir, ".claude", "skills", "*", "SKILL.md"))
	}
	f, err := os.OpenFile(log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err == nil {
		_, _ = fmt.Fprintf(f, "#%s found %d\n", pr, len(manifests))
		_ = f.Close()
	}
	for _, manifest := range manifests {
		_ = os.Remove(manifest)
	}
}

func trailer() string {
	decision := os.Getenv("FAKE_DASHP_DECISION")
	if decision == "" {
		decision = "commented"
	}
	return fmt.Sprintf(`{"decision":%q,"risk":"MEDIUM","findings":{"must_fix":0,"should_fix":1,"polish":0},`+
		`"panel":[{"name":"codex","model":"gpt-5.5","ok":true,"findings":1,"top":"MEDIUM"},{"name":"claude","model":"claude-opus-5.5","ok":true,"findings":0,"top":null}],`+
		`"blockers":[{"severity":"MEDIUM","domain":"money","reversible":false,"location":"src/pay.rs:88","gist":"a retried checkout charges the card twice"}]}`, decision)
}

func printAnswer(said string) {
	envelope, _ := json.Marshal(map[string]string{"answer": said})
	fmt.Println(string(envelope))
}

// dashpCalls is the argv of each review the run started, one line each.
func dashpCalls(t *testing.T, fixtures string) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(fixtures, "dash-p.log"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
}

var (
	sessionShape = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	elapsed      = regexp.MustCompile(`\b[0-9]+s\b`)
)

// steady replaces what differs from run to run: the directory the sandbox
// made, each session id, and how long a review took.
func steady(text, fixtures string) string {
	text = strings.ReplaceAll(text, fixtures, "<fixtures>")
	text = regexp.MustCompile(`<fixtures>/logs/run-[0-9]+`).ReplaceAllString(text, "<run>")
	text = sessionShape.ReplaceAllString(text, "<session>")
	return elapsed.ReplaceAllString(text, "Ns")
}

// react logs a reaction call to $FAKE_GH_DIR/reactions and answers an add
// with an id.
func react(args []string) int {
	joined := strings.Join(args, " ")
	f, err := os.OpenFile(filepath.Join(os.Getenv("FAKE_GH_DIR"), "reactions"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err == nil {
		_, _ = fmt.Fprintln(f, joined)
		_ = f.Close()
	}
	if strings.Contains(joined, "--method POST") {
		fmt.Println("77")
	}
	return 0
}

// reactionCalls is every reaction call the run made, one line each.
func reactionCalls(t *testing.T, fixtures string) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(fixtures, "reactions"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
}

// harnessOf is the agent dash-p was asked to drive.
func harnessOf(args []string) string {
	for i, arg := range args {
		if arg == "-H" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return "claude"
}

// transcriptWriter appends assistant blocks to the transcript of the
// session dash-p was given, under $CLAUDE_CONFIG_DIR, as Claude Code does.
// With no session named it writes nothing: that review's transcript is
// not known until it ends.
func transcriptWriter(args []string) func(block string) {
	session := ""
	for i, arg := range args {
		if (arg == "--session-id" || arg == "--resume") && i+1 < len(args) {
			session = args[i+1]
		}
	}
	dir := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-sandbox")
	if session == "" || os.Getenv("CLAUDE_CONFIG_DIR") == "" || os.MkdirAll(dir, 0o700) != nil {
		return func(string) {}
	}
	path := filepath.Join(dir, session+".jsonl")
	return func(block string) {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			return
		}
		defer func() { _ = f.Close() }()
		at := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
		_, _ = fmt.Fprintf(f, `{"type":"assistant","timestamp":%q,"message":{"content":[%s]}}`+"\n", at, block)
	}
}
