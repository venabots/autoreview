+++
paths = [
  "**/*.md",
  "**/*.mdx",
  "**/*.rst",
  "!docs/adr/**",
  "!docs/decisions/**",
  "!**/migrations/**",
  "!**/db/migrate/**",
  "!.github/**",
  "!.autoreview/**",
]
+++

## Documentation review

This change edits only documentation. Check it against the code, not against
taste.

- **Accuracy.** Every command, flag, setting, path, default and output that the
  text names exists in the code as the text says. Read the code to check it.
- **Examples.** Each example runs as written: its imports, its arguments, the
  order of its steps.
- **Links.** Each link and anchor points at a file or heading that exists.
- **Scope.** The text does not promise behavior the code does not have, and
  does not drop a warning that still applies.

Do not report wording, tone or formatting unless it makes the text wrong or
hard to follow. A blocking finding is text that would make a reader run the
wrong command, set the wrong value or skip a step that matters.
