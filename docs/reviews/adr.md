+++
paths = ["docs/adr/**", "docs/decisions/**"]
# Uncomment to let only a person approve an architecture decision.
# verdicts = "request-changes-only"
+++

## ADR review

This change adds or edits an architecture decision record. Judge the
decision, not the prose. Do not report style or wording unless it changes
what the record says.

- **Context.** The record states the problem and the forces on it: the load,
  the team, the deadline, what is already in place. A reader who was not in
  the room can tell why a decision was needed now.
- **Options.** The rejected options are real ones that a reasonable engineer
  would pick, each with the reason it lost. One straw man and the chosen option
  is not a choice.
- **Decision.** The decision follows from the context and the options. Name a
  claim that the record makes and the code or an earlier record contradicts.
- **Consequences.** The record names what gets harder, not only what gets
  easier: cost, operations, a lock-in, a migration it forces later.
- **Reversal.** The record says how hard the decision is to undo, and what
  would make the team undo it.
- **History.** A record that changes an earlier decision names it and marks it
  superseded. Its status and date are set.

A blocking finding is a decision that does not follow from its own context, a
consequence that a reader would hit and the record hides, or a contradiction
with an accepted record that the change does not supersede.
