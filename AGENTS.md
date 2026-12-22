# Agent Instructions

This project uses **bd** (beads) for issue tracking. Run `bd onboard` to get started.

## Quick Reference

```bash
bd ready              # Find available work
bd show <id>          # View issue details
bd update <id> --status in_progress  # Claim work
bd close <id>         # Complete work
```

## Session close

- Do not commit or push without the maintainer's go-ahead.
- Never run `bd dolt push` or `bd sync`.
- After changing beads: `bd export > .beads/issues.jsonl`, check that its line count equals the total in `bd stats`, and commit the JSONL when the maintainer says to commit.
- Leave stashes and branches alone unless the maintainer asks.
