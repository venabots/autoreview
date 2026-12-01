package autoreview

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/venabots/autoreview/internal/review"
)

// A run trusts the bundled copies to know --review-file and checks only
// installed copies. A bundled copy that lost it would review an ADR as
// code.
func TestTheBundledSkillsThatReviewKnowTheReviewFile(t *testing.T) {
	for _, path := range []string{"auto-review/SKILL.md", "recheck-pr/SKILL.md", "panel-review/SKILL.md", "panel-review/panel-review.sh"} {
		raw, err := fs.ReadFile(Skills(), path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), review.ReviewFileFlag) {
			t.Errorf("the bundled %s does not know %s", path, review.ReviewFileFlag)
		}
	}
}

// fakeDashp reads the prompt and answers as a panelist with no findings.
const fakeDashp = "#!/bin/sh\ncat >/dev/null\necho 'Model: fake'\necho 'No findings.'\n"

// panelReview runs panel-review.sh over one uncommitted change with one fake
// panelist, and returns what it printed, its exit code and its output
// directory.
func panelReview(t *testing.T, args ...string) (out string, code int, outDir string) {
	t.Helper()
	work, repo := t.TempDir(), t.TempDir()
	outDir = filepath.Join(work, "out")
	for name, body := range map[string]string{"dash-p": fakeDashp, "claude": "#!/bin/sh\nexit 0\n"} {
		if err := os.WriteFile(filepath.Join(work, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = repo
		if raw, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, raw)
		}
	}
	git("init", "-q")
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a\n")
	git("add", "a.txt")
	git("commit", "-qm", "a")
	write("a\nb\n")

	script, err := filepath.Abs(filepath.Join("skills", "panel-review", "panel-review.sh"))
	if err != nil {
		t.Fatal(err)
	}
	all := append([]string{script, "--uncommitted", "--panelist", "claude", "--out-dir", outDir}, args...)
	cmd := exec.Command("bash", all...)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "DASHP_BIN=", "PANEL_REVIEW_PANELISTS=", "PATH="+work+string(os.PathListSeparator)+os.Getenv("PATH"))
	raw, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(raw), code, outDir
}

// Every panelist reads the repository's review after the focus, under a
// heading that says it changes what to look for and not the format.
func TestEveryPanelistReadsTheRepositorysReview(t *testing.T) {
	file := filepath.Join(t.TempDir(), "review-adr-1.md")
	if err := os.WriteFile(file, []byte("Judge the decision, not the prose.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code, dir := panelReview(t, "--focus", "the decision", "--review-file", file)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	prompt, err := os.ReadFile(filepath.Join(dir, "prompt.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(prompt)
	focus, own := strings.Index(text, "## Reviewer focus"), strings.Index(text, "## The repository's review for this change")
	if focus < 0 || own < focus || !strings.Contains(text[own:], "Judge the decision, not the prose.") {
		t.Errorf("the prompt does not hold the review after the focus:\n%s", text)
	}
	if !strings.Contains(out, "- Repository review: `"+file+"`") {
		t.Errorf("the summary does not name the review:\n%s", out)
	}
}

// A review file that is not there stops the run before any panelist
// starts: reviewed without it, an ADR would get a code review.
func TestAReviewFileThatIsNotThereStopsTheRun(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.md")
	out, code, dir := panelReview(t, "--review-file", missing)
	if code != 1 || !strings.Contains(out, "--review-file "+missing+" is not a file that can be read") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "prompt.md")); err == nil {
		t.Error("the run wrote a prompt")
	}
}
