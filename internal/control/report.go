package control

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/venabots/autoreview/internal/sanitize"
)

// Text is the runs of a repository for a person to read. off is the PRs
// with autofix off, which matter most when no run is there to list them.
func Text(slug string, runs []Status, off []int) string {
	var b strings.Builder
	if len(runs) == 0 {
		fmt.Fprintf(&b, "no autoreview is open for %s\n", slug)
		if len(off) > 0 {
			fmt.Fprintf(&b, "autofix is off for %s\n", numbers(off))
		}
		return b.String()
	}
	for i, run := range runs {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(run.text(slug))
	}
	return b.String()
}

func (s Status) text(slug string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "autoreview is open for %s (pid %d): %s, %s\n", slug, s.PID,
		choose(s.Watching, "watching", "not watching"), choose(s.AutofixAll, "autofix on for your PRs", "autofix not on for all"))
	table := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, job := range s.Jobs {
		_, _ = fmt.Fprintf(table, "  #%d\t%s\t%s\n", job.PR, job.Progress, sanitize.Line(job.Title))
	}
	_ = table.Flush()
	if !s.Read {
		b.WriteString("your PRs: not read yet\n")
		return b.String()
	}
	if len(s.Yours) == 0 {
		b.WriteString("your PRs: none open\n")
		return b.String()
	}
	b.WriteString("your PRs:\n")
	for _, pr := range s.Yours {
		_, _ = fmt.Fprintf(table, "  #%d\t%s\t%s\n", pr.PR, choose(pr.Autofix, "autofix on", "autofix off"), sanitize.Line(pr.Title))
	}
	_ = table.Flush()
	return b.String()
}

func choose(yes bool, a, b string) string {
	if yes {
		return a
	}
	return b
}

func numbers(prs []int) string {
	out := make([]string, len(prs))
	for i, pr := range prs {
		out[i] = fmt.Sprintf("#%d", pr)
	}
	return strings.Join(out, ", ")
}
