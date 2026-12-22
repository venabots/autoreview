package control

// Help is what each command prints for --help.
const Help = `autoreview autofix|fix|review|stop|status: control autoreview from another
terminal, or from an agent.

Usage: autoreview autofix off PR ...    leave these PRs alone from now on
       autoreview autofix on PR ...     autofix them again
       autoreview autofix on|off all    every PR of yours, in the open view
       autoreview fix PR ...            fix your PR once
       autoreview review PR ...         review a PR now, whatever holds it
       autoreview stop PR ...           stop the review or fix that is running
       autoreview status [--json]       what is running, and what autofix covers

Run it inside a checkout of the repository. It talks to the autoreview that is
open for that repository on this machine.

autofix off also stops the fix that autofix has running on the PR. It does not
need autoreview to be open, and it lasts: a view that opens later leaves the PR
alone too, until autofix on. A fix that a person started goes on; stop stops it.

autofix on|off all lasts as long as the open view does. The setting
mine.autofix says how the view starts.

The exit status is 0 when everything asked for was done, and 1 when it was not.
`
