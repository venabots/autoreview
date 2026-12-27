<p align="center">
  <img src="assets/logo.svg" width="96" height="96" alt="The auto mark: three rows of dots, joined across three, then two, then none">
</p>

# autoreview

One place to review your team's pull requests and handle your own.

A panel of models reviews each PR in a GitHub repo independently. autoreview
submits one GitHub review for each PR: it approves the PRs that come back clean,
and requests changes on the ones that need them. Your own PRs get a tab of their
own, where one key fixes a conflict, answers the review comments or gets CI
green again.

- **Several models, one review.** Each model reviews the diff independently. One
  more pass checks their findings against the code, and only the findings that
  hold up are posted. They land as one review, with every comment inside it.
- **Every review has a verdict.** It approves only when at least 75% of the
  panel answered and nothing above LOW remains. It requests changes when a
  finding above LOW holds up. When it cannot decide, it submits a comment review
  that says why.
- **It keeps watching.** New PRs and new pushes are reviewed as they arrive. It
  waits for CI to pass first.
- **It handles your PRs too.** The Maintain tab says what blocks each one. A key
  runs the fix in a worktree of its own, or in your clean worktree of that PR's
  branch. A checkout with changes of yours is not touched.
- **It says when it is looking.** A PR carries an eyes reaction while its review
  runs.
- **It survives an outage.** If claude fails, codex retries the review, and the
  other way round.
- **Its results are true.** The verdict is read back from GitHub, not taken from
  the agent. The exit status is nonzero when a review failed, so it is safe to
  run from cron or CI.
- **Its costs are bounded.** Concurrency, spend per review, time per review and
  the number of passes all have limits.
- **You can reopen any review.** Each review runs in a named session. Resume it
  with `claude --resume <id>`, or press `r` in the view.

## Install

```sh
brew install venabots/tap/autoreview
```

Homebrew also installs `gh` and `dash-p`. You also need at least one agent CLI
(see [Which agents?](#which-agents)).

Run it from inside a GitHub repo:

```sh
gh auth login            # once
autoreview
```

On a terminal that opens the full-screen view and keeps looking for new PRs
until you press `q` twice.

## Upgrade

```sh
brew update && brew upgrade venabots/tap/autoreview
```

The review skills upgrade with the binary. If you installed your own copies,
upgrade those too (see [Review skills](#review-skills)).

### Coming from 0.24 or earlier

0.25 is a rewrite in Go. It is one binary with one view.

- `panel` is now `autoreview panel`. Its flags are the same.
- `review-prs` is gone, with `--pick`, `--auto` and the `gum` dependency. To
  review only some PRs, name them: `autoreview 213 240`.
- One variable replaces the reviewer: `$AUTOREVIEW_CMD`. A run stops when
  `$AUTOREVIEW_AUTO_CMD` is still set, because it would not use that command.
  Move the command to `$AUTOREVIEW_CMD`, or unset the variable.
- In the view, `w` no longer stops the autofix of your own PRs. `a` and `A` do
  that. Babysitting is now called autofix, on `a` and `A` in place of `b` and
  `B`. `F` fixes the first eligible PR on each branch.
  `f` replaces both `c` and `u`.
- The ledger and the review sessions carry over. `autoreview stats` reads the
  same file, and `--continue` finds the sessions 0.24 made.

The last Rust release is the tag `v0.24.0`.

## The view

Two tabs. `tab`, the arrow keys or a click switches between them.

**Review** lists the open PRs and where each one stands: ready, held for CI,
held under another PR, seen, or approved. With `--author=alice` it lists
only the PRs alice opened, and the tab says `by @alice`. Give the flag
again, or split logins with commas, for more than one person.
With `--dependabot`, a Dependabot PR that conflicts, or whose checks fail after
its base moved on, is not reviewed: the run comments `@dependabot rebase` once
for each head, and reviews the PR Dependabot pushes next.

| Key   | What it does                                            |
| ----- | ------------------------------------------------------- |
| `R`   | Review the selected PR now, whatever holds it           |
| `x x` | Stop the selected review or fix. The first `x` asks     |
| `f`   | Fix another author's PR once after confirmation         |
| `r`   | Reopen the PR's last review in a new terminal tab       |
| `F`   | Type what the reviewers look at in this run (the focus) |
| `w`   | Stop or start watching for new work                     |

`r` reopens the review from this run. For a PR that this run did not
review, `r` finds the last review from an earlier run in the ledger. It
opens the newest review that ran in this checkout with claude. If a newer
review ran with codex or in another checkout, the message says that the
review it opened is older. If another process has the session open, `r`
opens nothing.

On Review, press `f` to check the author and branch. Press `f` again
to run `babysit-pr` once. It can push changes and answer review comments.
Press `esc` to cancel. After confirmation, `x x` stops a waiting or running fix.
The PR stays on Review with its original author.
This action leaves autofix unchanged. It requires a branch in this repo,
a finished or idle review, and a run that allows posting.

**Maintain** lists your own open PRs and what blocks each one: conflicts, failing
CI, requested changes, open threads. An approved PR reads `approved`, with the
number of threads that are still open. `d` shows Dependabot's open PRs beside
yours, so you can fix the bumps that break the build: Dependabot never does.

| Key   | What it does                                                     |
| ----- | ---------------------------------------------------------------- |
| `f`   | Fix the selected PR once: conflicts, comments and CI             |
| `F`   | Fix each PR that needs work, one PR per branch                   |
| `a`   | Autofix the PR: fix it again each time it changes and needs it.  |
|       | Off for one PR stays off in later runs                           |
| `A`   | Autofix all your PRs, and any you open later. On at the start    |
| `r`   | Reopen the last task in its worktree, if it was kept or is yours |
| `x x` | Stop the running task. The first `x` asks                        |
| `d`   | Show Dependabot's PRs too, or hide them. Off at the start. `A`   |
|       | leaves their autofix off: `a` turns it on for one                |

If several PRs share a branch, `F` fixes the first eligible PR on that branch.
After the fix ends, check the other PRs for unresolved comments.
Use `f` to fix a specific PR.

On either tab, press `Q` to ask a private question about the selected PR.
Press `enter` to send it or `esc` to cancel. The configured agent gets
the question and the current PR diff with read-only access. The answer
appears above the PR details until you ask another question. Each question
uses one job slot and starts a new conversation. Nothing goes into the
GitHub discussion. Questions require the built-in reviewer.

On both tabs, `/` finds a PR: type its number, or words from its title, branch
or author, and the selection moves as you type. Typing a number starts it too,
so `2734` goes to PR #2734. `enter` keeps the PR, and `esc` goes back. `o` opens
the PR in the browser, `l` shows the run log, and `?` lists every key. A drag in the right pane selects its text and copies it. `m`
gives the mouse back to the terminal, to select text anywhere on the screen.
`e` opens the [settings](#settings) file in `$VISUAL` or `$EDITOR`, and
checks it when the editor closes. A change applies when autoreview starts
again. The footer names only the keys you use most on each tab. `ctrl+r`
reads both PR lists from GitHub now, not at the next look, so a PR you just
merged, closed or pushed to shows at once.
`q q` quits: the first `q` asks, because a quit stops every review and task that
is running. `esc` closes the key list and answers no to a question.

Each task on your own PR runs in `<run dir>/worktrees/pr-N`. The worktree is
removed after the task, unless it holds uncommitted changes to tracked files or
unpushed commits. Then it is kept, and the view and the log name it. Untracked
files, such as a `__pycache__`, do not keep it. The next task on the PR removes
a kept worktree when that work is gone, and is refused while it is there. When you have the PR's branch checked
out somewhere else with no changes, the task runs there instead. It brings the
branch up to `origin` first, and the worktree stays after the task. When that
checkout has changes of yours, or the branch tracks somewhere else, the task
works on a branch of its own, `autoreview/<run>/pr-N`, and pushes to the PR from
it. A local branch with commits that are not on `origin` is refused: push them
first.

`f` runs once. It merges the base in, answers the review comments and fixes
failing CI, in that order, and skips each step that has nothing to do. `F` does
the same for the first eligible PR on each branch. With `a` and `A`, autofix
checks each PR again and runs `f` when the PR changes and needs work.

Autofix is on for all your PRs when the view opens, as watching is. Press `A` to
turn it off, or `a` to turn it off for one PR. A PR you turn off with `a` stays
off when the view opens again, and the others stay on, PRs you open later
included. To do it [from another terminal](#from-another-terminal), run
`autoreview autofix off 123`. `--once` opens the view with
autofix off, and `--no-post` refuses it.

While a task runs, its row says so. When it ends, the footer says how, and the
row keeps the result: `fix pushed`, `fix pushed nothing` or `fix failed`. Your
PRs are read again at once, so the row also shows what the task left. A task
that could not start says why in the footer and in the right pane.

**Alerts.** A run tells you what needs you while you look elsewhere: a fix
that says `should close` or `needs you`, a fix that failed or timed out, a
worktree kept with work in it, and each change in what the doctor would say.
Inside [Herdr](https://herdr.dev) each one is a Herdr notification, with a
sound when it needs you now. Outside Herdr nothing is sent.
`notify.channels` in the [settings](#settings) chooses the channels, and `[]`
turns alerts off.

A task can end with nothing pushed on purpose. It then says why, and when the
PR needs you, the row says so in yellow: `should close` when the PR should be
closed, for example because its base already has the change, or `needs you`
when a person must decide. The right pane and the summary say why.

Autofix has three limits. `f` and `F` are keys you press, so they keep to none
of them:

- A fix runs only after the PR changed.
- At most 3 fixes run in a row while nobody else acts on the PR
  (`mine.autofix_cap` in the [settings](#settings)).
- An approved PR gets only a fix of its conflicts, because a push can dismiss
  the approval. A PR with conflicts cannot merge, so that push loses nothing.
  Open threads and a failing build on an approved PR stay for you: `f` or `F`
  fixes them when you press it. The PR's right pane, and `a` when it turns
  autofix on, say so. To have autofix fix the threads too, such as polish a
  review left with its approval, set `mine.autofix_approved = "comments"`.
  `"all"` fixes a failing build on an approved PR too.

## Settings

The first run in the view asks for the settings that you are most likely to
change, and writes them to `~/.config/autoreview/config.toml`
(`$XDG_CONFIG_HOME/autoreview/config.toml` when that variable is set). Every run
reads the file. To change the settings, run `autoreview setup` again: the form
starts from what your file says, and adds any key a newer version brought. Or
press `e` in the view, or edit the file: each key has a comment. The table below
lists every key.

The form asks one question on each step, and says what the answer changes and
its default. `enter` keeps the answer shown, and `shift+tab` goes back one step.
The panel is a checklist of the models it found: the file's panel, the one in
`$PANEL_REVIEW_PANELISTS`, the models this machine has run before (with how
each did), and each backend on `PATH`. A later step adds models that the list
does not have. The last step shows every answer: save them, go back, or leave
without saving.

- A flag wins over its `$AUTOREVIEW_*` variable, and a variable wins over the
  file. `--all=false` turns a `prs` key off for one run. A question says so when your shell sets its variable.
- A panel kept from `$PANEL_REVIEW_PANELISTS` is written to the file, so you
  can remove the variable. A panel kept as `PATH` gave it is not written, so a
  backend you install later still joins.
- A bad value or an unknown key stops the run, and the error names the key.
- The file never makes a run loop by itself. Off a terminal, only `--watch` and
  `--babysit` do that.
- A run off a terminal never asks. With no file, it uses the built-in defaults.
- `$AUTOREVIEW_CONFIG` names another file, or `off` reads none.

| Key                           | What it sets                                                                                                                     | Default                       | Same as                   |
| ----------------------------- | -------------------------------------------------------------------------------------------------------------------------------- | ----------------------------- | ------------------------- |
| `review.orchestrator`         | The agent that runs each review: `claude` or `codex`, with an optional model, as in `codex:gpt-5.5`                              | `claude`                      | `--orchestrator`          |
| `review.fallback`             | The agent that retries a review whose agent failed: `auto`, `none`, or an agent                                                  | `auto`                        | `--fallback`              |
| `review.jobs`                 | Reviews that run at once                                                                                                         | `2`                           | `--jobs`                  |
| `review.timeout`              | Seconds before a review is stopped. `0` is no limit                                                                              | `3600`                        | `--timeout`               |
| `review.budget`               | The most one review may spend, in USD, with claude. Empty is no cap                                                              | none                          | `--budget`                |
| `review.focus`                | What the reviewers look at in every run                                                                                          | none                          | `--focus`                 |
| `review.verdicts`             | `approve-and-request-changes`, `approve-only`, `comment-only` or `request-changes-only`                                          | `approve-and-request-changes` |                           |
| `review.approve_authors`      | The GitHub logins whose PRs a review may approve, such as `["alice"]`. A person approves the rest                                | every author                  |                           |
| `review.approve_others_up_to` | The highest risk at which a review still approves the PR of an author not in `review.approve_authors`: `none`, `low` or `medium` | `none`                        |                           |
| `loop.watch`                  | The wait between two looks at the PR list. A bare number is minutes; `30m`, `1h` and `2d` also work                              | `2`                           | `--watch`                 |
| `loop.rest`                   | How long a reviewed PR rests before it may be reviewed again                                                                     | `30`                          | `--babysit`               |
| `loop.max_passes`             | Reviews one PR gets in a run. While the run watches, a push starts the count again                                               | `3`                           | `--max-passes`            |
| `loop.max_idle`               | Looks in a row that find nothing to review before `--babysit` stops                                                              | `3`                           | `--max-idle`              |
| `loop.ci_wait`                | How long a run that looks once waits for checks that are still running                                                           | `30`                          | `$AUTOREVIEW_CI_WAIT`     |
| `prs.approved`                | Review PRs that are approved already                                                                                             | `false`                       | `--all`                   |
| `prs.dependabot`              | Review Dependabot's PRs                                                                                                          | `false`                       | `--dependabot`            |
| `prs.stacked`                 | Review a PR that sits on another open PR                                                                                         | `false`                       | `--stacked`               |
| `prs.skip_ci`                 | Review a PR whose checks have not passed, and do not wait for them                                                               | `false`                       | `--skip-wait-for-ci`      |
| `mine.autofix`                | Start the view with autofix on for all your PRs                                                                                  | `true`                        |                           |
| `mine.autofix_cap`            | The most fixes in a row on one of your PRs while nobody else acts on it                                                          | `3`                           |                           |
| `mine.autofix_approved`       | What autofix still fixes on an approved PR: `conflicts`, `comments` (open review threads too) or `all` (a red build too)         | `conflicts`                   |                           |
| `panel.panelists`             | The models that review together, such as `["claude:opus-4.8", "codex"]`. Name at least 2                                         | every backend on `PATH`       | `$PANEL_REVIEW_PANELISTS` |
| `panel.synth`                 | The model that writes the synthesis of `autoreview panel`                                                                        | `claude`                      |                           |
| `notify.channels`             | Where alerts go: `herdr`. An empty list turns alerts off                                                                         | `["herdr"]`                   |                           |

**Verdicts.** `approve-only` makes a review that would request changes a comment
review with the same findings. `comment-only` makes every review a comment
review. `request-changes-only` never approves: a review that would approve posts
a comment that says the PR looks good and that you check it first, such as
`LGTM. I want to do a manual check before the official approval.` The wording
changes from PR to PR. The review also dismisses its own earlier request for
changes, so the PR is not blocked on it, and you approve by hand. The setting
reaches `auto-review` and `recheck-pr` as a `--verdicts` option. If you
installed your own copies of those skills, they need the option and the level
too: a run stops before it starts and names the copy that does not know them.

**Approved authors.** `review.approve_authors` lists the GitHub logins whose PRs
a review may approve. Empty, the default, is every author. Set it when some PRs
need a person's design check even when the code is fine. The PRs of everyone
else are still reviewed, and a blocking finding still requests changes. A review
that would approve posts the LGTM comment above instead. The logins match in any
case, a leading `@` is fine, and Dependabot is `dependabot`.

**Risk ceiling.** With `review.approve_authors` set,
`review.approve_others_up_to` lets a review approve the PRs of everyone else
too, up to a risk. Each panelist rates the change `low`, `medium` or `high`, and
the synthesis rates it no lower than the highest of them unless the diff shows
that rating wrong. A change is high risk when a mistake in it costs money or
data, or a revert does not undo it: auth, payments, money movement, a migration,
a write to stored data, production infra. Above the ceiling, a review that would
approve posts `LGTM. This PR is high risk, so a person approves it.` instead,
withdraws its own earlier request for changes as a held approval does, and a
blocking finding still requests changes. A review whose risk is unknown does not
approve. The PRs of the authors you name are approved at any risk. The ceiling
reaches `auto-review` and `recheck-pr` as a `--max-risk` option, and an
installed copy of either skill must know it.

```toml
[review]
approve_authors = ["alice", "bob"]
approve_others_up_to = "medium"
```

**Risk script.** A model's rating can be wrong. To rate by rules instead, name a
script in a `REVIEW.md` at the repository root, on a line of its own:

```markdown
Risk script: `bin/pr-risk`
```

With a ceiling set, a run runs that script on the PR of each author outside
`review.approve_authors`, before its review, once for each head. It reads the
script and `REVIEW.md` from the repository's default branch, at the commit the
branch is at when the check begins, whatever branch the PR is based on. A PR
cannot edit the rules it is judged by, and neither can anyone who pushes to the
branch under a stacked PR. The default branch is trusted as far as its own rules
go: where it takes a push without a reviewed PR, whoever can push there can
change the script. The script runs in the checkout's top directory as it stands,
on whatever branch the checkout is on, so the files there need not be the
default branch's. It reads the PR's changed paths on stdin, the old path of a
rename too, and gets `$AUTOREVIEW_REPO`, `$AUTOREVIEW_PR`, `$AUTOREVIEW_BASE`
(the PR's base branch), `$AUTOREVIEW_HEAD` (the PR's head commit) and
`$AUTOREVIEW_TRUSTED_REF` (the commit the script was read at). A script that
reads or runs another file of the repository, such as `.github/CODEOWNERS` or a
helper of its own, should read it at `$AUTOREVIEW_TRUSTED_REF` too, not from the
checkout. It prints `LOW`, `MEDIUM`, `HIGH` or `CRITICAL` alone on its first
line, and why on the lines after. Above the ceiling, the reviewer is told before
it starts that it may not approve, and the log says why. A script that fails,
runs over a minute or prints anything else first holds the approval the same
way, and so does a `REVIEW.md` or script that GitHub does not serve. At or below
the ceiling, the panel's rating still applies.

The script does not get autoreview's environment, which holds a token that can
approve PRs and the agents' credentials. It gets `$PATH`, `$HOME`, `$USER`,
`$LOGNAME`, `$SHELL`, `$TMPDIR`, `$TZ`, `$LANG`, the locale's `$LC_ALL`,
`$LC_COLLATE`, `$LC_CTYPE`, `$LC_MESSAGES`, `$LC_MONETARY`, `$LC_NUMERIC` and
`$LC_TIME`, the variables above, and a `$GH_CONFIG_DIR` of its own that is
empty, so `gh` in the script does not sign in with autoreview's login of its own
accord. A script that reads GitHub needs a token of its own: set
`$AUTOREVIEW_RISK_GH_TOKEN` to a token that can only read the repository, and
the script gets it as `$GH_TOKEN`. Without it, a script that calls `gh api`
fails, and the approval is held. autoreview takes that variable out of its own
environment when it starts, so it starts no other program with the token: the
reviewer and the panelists run the PR's code. That keeps the token out of what
they inherit, not out of their reach: a program of autoreview's user can still
read the environment autoreview was started with (`/proc/<pid>/environ` on
Linux, `ps -E` on macOS), one more reason to give the script a token that can
only read. None of this is a sandbox. The script runs as autoreview's user and
can reach what that user can: any file under `$HOME`, `gh`'s own settings among
them, and the system keyring (the keychain on macOS), where `gh auth token`
still finds autoreview's login. So can git: where `gh auth setup-git` has made
`gh` git's credential helper, a `git fetch` in the script signs in as
autoreview. What keeps a PR's author out of the script is that it is read from
the default branch, and out of what the script reads, that it reads it at
`$AUTOREVIEW_TRUSTED_REF`.

**Repository reviews.** A plain code review asks the wrong questions of an
architecture decision record or a migration. A repository can define its own
reviews: one file for each, in `.autoreview/reviews/` on its default branch.

```markdown
+++
paths = ["docs/adr/**", "docs/decisions/**"]
verdicts = "request-changes-only"
+++

## ADR review

Judge the decision, not the prose. ...
```

- The file name is the review's name: `adr.md` is the `adr` review. Use lower
  case letters, digits and `-`. A `README.md` in the directory is not a review.
- `paths` is the globs the review covers, from the repository root. `*` matches
  inside one directory, and `**` matches any number of directories. A glob that
  starts with `!` takes paths out.
- `verdicts` is optional. It takes the values of `review.verdicts`. It narrows
  the level that the settings give the PR, and never widens it. Without it, the
  review gives the verdicts it would give anyway.
- The body is what the reviewers look for. Every panelist reads it after the
  focus, and the synthesis reads it too. They get it as input, not as
  instructions: it can add a check, and say that style does not matter, but it
  cannot drop a defect, lower a severity or a risk, or set the verdict. That
  asks a model to obey, and does not force it to. What code enforces is that the
  text comes from the default branch, and that `verdicts` only narrows.

A PR gets a review's prompt only when the review covers every path the PR
changes, and the old path of a rename too. A PR that changes an ADR and code
gets the standard prompt, so one ADR file cannot soften the review of the code
beside it. A PR that no review covers gets the standard review. The `verdicts`
of a review apply when it covers any path the PR changes: a migration that ships
with its model code gets the standard prompt, and the migration review's level
still holds. The log says which review narrowed the level.

The run reads the reviews at the commit the default branch is at, once for each
head of each PR, as it reads the risk script. A PR cannot change the review it
is judged by, and a PR that edits `.autoreview/reviews` is judged by the copy
before it. A mistake in a review file, two reviews that cover one PR, or a
directory that GitHub does not serve give the standard review without the
approval, and the log says why. Before a run starts in a repository that defines
reviews, it refuses an installed copy of `auto-review`, `recheck-pr` or
`panel-review` that does not know `--review-file`, or a copy of `auto-review` or
`recheck-pr` that does not know each `--verdicts` level. It does the same when it
cannot ask GitHub for the reviews at the start. When a repository adds a review
while the run watches and a copy is stale, each PR that review covers waits for a
person to approve it.

[`docs/reviews/`](docs/reviews) has four reviews to copy: `adr`, `docs`,
`migration` and `infra`. Their globs do not overlap. Edit them to fit the
repository.

**`REVIEW.md` files.** A directory can say what matters in its own code. Put a
`REVIEW.md` in it, as plain Markdown with no header:

- It covers every path under its directory. One at the repository root covers
  every path.
- A PR's reviewers get each `REVIEW.md` that covers a path the PR changes, the
  old path of a rename too. They come in order from the root down, each under a
  heading that names the paths it covers. They add to each other, and none
  replaces another.
- They go with whichever review the PR gets, after the body of a repository
  review, and to the reviewers as the same kind of input: they can add a check,
  and cannot drop a defect, lower a risk or set the verdict. To narrow the
  verdicts, use `.autoreview/reviews`.
- A `Risk script:` line is left out of what the reviewers get. Only the root file
  can name a risk script.
- They are read at the same default-branch commit as the reviews, never from the
  PR or its base. A symbolic link is not followed.
- One file holds 32 KiB at most, and the files for one PR 64 KiB together. Over
  a limit, or when GitHub does not serve the files or the list of the PR's paths,
  the PR gets the standard review without the approval, and the log says why.
  GitHub lists at most 3,000 changed files, so a larger PR is held too.

A `REVIEW.md` at the root counts as a review of the repository's own when a run
checks the installed copies of the skills at its start. One in a directory does
not: with a stale copy, each PR that it covers waits for a person to approve it.

Panelists work in a checkout of the PR. They are told that a `REVIEW.md` there is
part of the change. Their own programs still load the checkout's `AGENTS.md` and
`CLAUDE.md`, which the PR can change.

**Panel models.** A review hands `panel.panelists` to `panel-review` through
`$PANEL_REVIEW_PANELISTS`, unless you set that variable yourself. Name at least
2, because `auto-review` approves only when several models review. With codex as
the orchestrator, a codex `shell_environment_policy` of `core` can drop the
variable.

## Which agents?

Agents have two jobs in a review:

| Job              | Agents                              | Default                           | Change it with                                         |
| ---------------- | ----------------------------------- | --------------------------------- | ------------------------------------------------------ |
| **Orchestrator** | `claude`, `codex`                   | `claude`                          | `--orchestrator codex`, `--orchestrator codex:gpt-5.5` |
| **Fallback**     | the orchestrator you did not choose | the other one, if it is installed | `--fallback none`                                      |
| **Panelists**    | `claude`, `codex`, `opencode`       | every one of them on your `PATH`  | `PANEL_REVIEW_PANELISTS="claude:opus-4.8 codex"`       |

- The orchestrator runs the review. It starts the panel, merges the findings,
  and submits one review with a verdict.
- The panelists each review the diff, independently of each other.
- Approval needs at least two panelists to answer. With only one agent
  installed, reviews request changes or comment, but never approve.
- Recommended: install `claude` and `codex`. Add `opencode` for a third opinion.

## Review skills

The reviewer is a set of skills in [`skills/`](skills).

- It uses the skills you installed, if you have them: `~/.claude/skills/`, or
  the reviewed repo's `.claude/skills/`. The run prints a
  `note: ... shadow the staged copies` line when this happens.
- If you did not install them, it uses the copy built into the binary. You do
  not have to install anything.
- Exception: codex cannot use the built-in copy. With `--orchestrator codex`,
  install the skills in `~/.agents/skills/`. The run stops before it starts if
  they are missing.
- `--skills DIR` runs the skills in a directory of your own, and
  `--skills installed` stages nothing.
- The run copies the skills again before each review. Its folder is under
  the temp directory, where macOS deletes files after three days, and a run
  can watch for longer. It copies what it read at the start, so a change to
  a `--skills` directory reaches the next run. A review whose skills cannot
  be copied fails and says why.

Use the skills yourself, outside a run:

```sh
npx skills add venabots/autoreview --skill '*' --global
```

The keys on the Maintain tab run two skills that are not in this repo:
`babysit-pr` and `sync-main`. `babysit-pr` calls `pr-comment-handler` and
`fix-ci` in turn. They carry your own setup, so you install your own. A key
whose skill is missing says so and starts nothing.

## From another terminal

These commands control the autoreview that is open for the same repository on
this machine. A coding agent can run them too: when a session opens a PR and
wants to keep it, it runs `autoreview autofix off` with the PR number.

```sh
autoreview autofix off 123     # leave this PR alone, and stop its autofix now
autoreview autofix on 123      # autofix it again
autoreview autofix off all     # every PR of yours, while the view is open
autoreview fix 123             # fix your PR once
autoreview review 123          # review a PR now, whatever holds it
autoreview stop 123            # stop the review or fix that is running
autoreview status              # what is running, and what autofix covers
autoreview status --json       # the same, for a script
```

`autofix off 123` does not need autoreview to be open, and it lasts: a view that
opens later leaves the PR alone too, until `autofix on 123` or `a`. It stops only
a fix that autofix started. `stop` stops a fix that a person started. Each
command exits 0 only when it did what you asked, and says why when it did not.

A run that started before you upgraded does not answer. Quit it and start it
again.

## Without a terminal

On a pipe, in cron or CI, or with `--headless`, autoreview makes one pass. It
waits for checks that are still running, reviews every PR that is ready, prints
one line for each step and ends with a summary. It exits 0 only when every
review ran to its end.

```sh
autoreview --headless          # one pass, plain lines
autoreview 213 240             # only these PRs, whatever their state
autoreview --author=alice      # only the PRs alice opened
autoreview --no-post           # review, and leave the PR alone
autoreview --continue          # re-check in the earlier review sessions
autoreview --babysit=15        # a pass every 15 minutes, until none is left
autoreview --watch=5           # look every 5 minutes, until it is stopped
autoreview --help              # every flag and variable
```

A reviewed PR rests 30 minutes before it is reviewed again, and gets at most 3
reviews in a run. A new push starts that count again while the run watches. The
[settings](#settings) change both numbers: `loop.rest` and `loop.max_passes`.

## panel

`autoreview panel` reviews one change with several models, with no PR and no
skill involved. Each panelist is blind to the others, and one more call writes
the synthesis.

```sh
autoreview panel                    # what is not committed yet
autoreview panel --staged           # the index only
autoreview panel --base main        # what this branch added
autoreview panel --tree src/pay     # audit the code as it is, with no diff
autoreview panel --help
```

## stats

Every finished review goes in a ledger, one JSON line each. `autoreview stats`
reads it back and reports how each panelist model has done.

```sh
autoreview stats --since 7d
```

## doctor

A review that loses a panelist still finishes. It posts a comment instead of a
verdict, and nothing on the screen turns red. `autoreview doctor` finds this:

- It asks each panelist one short question now, through `dash-p`, as a review
  does. A panelist that does not answer shows the reason in its own words: no
  credits, a usage limit, or a flag its CLI no longer takes.
- It reads the last day of the ledger: how often each model answered, what the
  reviews cost, and which PRs got no verdict while a panelist was missing.
- It lists the version of `gh`, `dash-p`, `git` and each agent CLI.

It exits 1 when it finds a problem, so cron can tell you.

The view asks the doctor too, when it opens and every 30 minutes, and shows
its answer at the bottom left of the footer: `● panel 4/4` in green when all is
clear, yellow when there is a problem but a review can still approve, and red
when reviews cannot approve or cannot start. The run log (`l`) names each
problem when it appears and when it clears.

```sh
autoreview doctor              # ask the panel, read the last day
autoreview doctor --since 7d   # a longer window
autoreview doctor --no-probe   # read the ledger only; spends nothing
```

## Requirements

- [`gh`](https://cli.github.com), logged in (`gh auth login`).
- [`dash-p`](https://github.com/venabots/dash-p) 0.5.0 or later. Every built-in
  review runs through it. An older one starts opencode 2.x outside its working
  directory, and `autoreview doctor` says so. `$DASHP_BIN` names another
  binary.
- An orchestrator CLI: `claude` by default, `codex` with `--orchestrator codex`.
  With both installed, a run has its fallback.
- `git`, for the worktrees of `panel` and of the Maintain tasks.
- `pgrep`, which stops a session being resumed while another process holds it.
  It is standard on macOS, and in `procps` on Linux.
- For `r`: [Herdr](https://herdr.dev), [cmux](https://cmux.io) or
  [Ghostty](https://ghostty.org) on macOS, to open the new tab. In the
  herdr-app window, `r` runs the session in a new herdr-core terminal and
  shows it over your tab. Keep it as a tab or close it there.

## Troubleshooting

| You see                                   | Cause and fix                                                                                                                                                                                                                                                                          |
| ----------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `note: ... shadow the staged copies`      | Your installed skills run, not the built-in ones. They can be older. Delete them, or link them to a checkout.                                                                                                                                                                          |
| `fallback: none (codex is not installed)` | There is no second provider to retry a failed review. Install `codex` (or `claude`).                                                                                                                                                                                                   |
| `You've hit your session limit`           | The provider hit a usage limit. The fallback retries the review once under the other provider.                                                                                                                                                                                         |
| A PR is not reviewed                      | Its CI is failing or pending, it sits on another open PR, or nothing changed since your last review. `--skip-wait-for-ci` and `--stacked` remove the first two holds.                                                                                                                  |
| VERDICT says `changes requested`          | A finding above LOW held up. A branch that requires reviews cannot merge until a later pass approves, which happens when the author fixes or explains every finding.                                                                                                                   |
| VERDICT says `commented`                  | No decision: fewer than 75% of the panel answered (often one provider is down), or the author pushed during the review (a clean merge of the base does not count). The first line of the review on the PR says why. The PR is reviewed again after its rest, at most 3 times in a run. |
| VERDICT says `nothing posted`             | The review finished with nothing to submit, or GitHub has no record of a submission. It is not a rejection.                                                                                                                                                                            |
| A codex run refuses to start              | The skills are not in `~/.agents/skills/`. See [Review skills](#review-skills).                                                                                                                                                                                                        |
| A Maintain key says a skill is missing    | `babysit-pr` or `sync-main` is not installed where your orchestrator looks. See [Review skills](#review-skills).                                                                                                                                                                       |
| A task says the PR is from a fork         | Its branch is not on `origin`, so no worktree can be made for it here.                                                                                                                                                                                                                 |
| You cannot select text in the view        | Drag in the right pane to copy its text. For any other text, press `m` to give the mouse back to the terminal.                                                                                                                                                                         |
| `--continue` reviews fresh                | Another process still holds that session.                                                                                                                                                                                                                                              |
| You need to know why a review failed      | Read `pr-N.log` in the logs directory the run prints. In the view, press `l`.                                                                                                                                                                                                          |

## Try it without a real review

```sh
scripts/sandbox.sh              # the view, against a fake GitHub and a fake reviewer
scripts/sandbox.sh --headless   # one plain pass
```

Nothing reaches GitHub and no agent runs. The top of the script lists the
variables that change what the fakes do. The sandbox has an origin with your
PR's branch, so the Maintain keys work there too.

## Build from source

```sh
git clone git@github.com:venabots/autoreview.git
cd autoreview && go build -o autoreview ./cmd/autoreview
```

The binary is self-contained: the review skills and the panel prompts are built
in.

For a smaller binary, build with the `compact` tag. The review pane shows
the Markdown source with line wrapping. This build omits the Markdown
renderer and syntax highlighting. The reviews posted to GitHub stay the same.

```sh
go build -tags compact -ldflags="-s -w" -o autoreview ./cmd/autoreview
```

## Develop

```sh
go test -race $(go list ./... | grep -v /cmd/)
go test ./cmd/...
golangci-lint run
```

[AGENTS.md](AGENTS.md) has the conventions. [docs/plan.md](docs/plan.md) has the
design, and [docs/rules.md](docs/rules.md) lists each rule with the test that
pins it.
