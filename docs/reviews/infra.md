+++
paths = [
  ".github/workflows/**",
  ".github/actions/**",
  "**/*.tf",
  "**/*.tfvars",
  "**/Dockerfile",
  "**/*.dockerfile",
  "**/docker-compose*.yml",
  "**/fly.toml",
]
# Uncomment to let only a person approve an infrastructure change.
# verdicts = "request-changes-only"
+++

## Infrastructure review

This change edits only CI, build or infrastructure files. It runs with more
access than application code, and some of its mistakes cannot be undone.

- **Blast radius.** Name what the change touches when it applies: which
  environment, which service, every resource it replaces or destroys.
- **Secrets.** No secret is written into a file, a log or an image layer. A
  workflow that a fork's PR can start gets no secret and no write token.
- **Permissions.** Each token, role and workflow gets the least it needs. A
  workflow sets `permissions:` and does not widen it without a reason.
- **Supply chain.** A third-party action is pinned to a commit SHA, and an
  image to a digest or an exact version. Nothing pipes a script from the
  network into a shell.
- **Rollback.** Say how to undo the change, and name a step that cannot be
  undone, such as a deleted volume or a replaced database.
- **Drift.** Values that must match across files, such as a version, a region
  or a port, still match.

A blocking finding is a leaked secret, a permission wider than the change
needs, an unpinned dependency that runs with write access, or a destroy or
replace that the PR does not say it intends.
