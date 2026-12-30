# AGENTS.md

Guidance for AI coding agents in `farvoo-fatura`.

## Stack & Layout

- Go fiscal & print agent: `apps/fiscal-agent` (`farvoo-fiscal-agent`)
- Rules: `.cursor/rules/*`
- Shared delivery gates: `scripts/agent-gates/gate.sh` (see [`scripts/agent-gates/README.md`](./scripts/agent-gates/README.md))

## Checks (commit gate)

Once per clone: `bash scripts/agent-gates/gate.sh install`. From then on Git itself refuses a commit or merge whose `apps/` content was not checked. Never use `--no-verify` to get past it.

Before a commit that touches `apps/`, `git add` the changes, then:

1. Remove redundancy yourself, then `bash scripts/agent-gates/gate.sh scan`: an AI that did not write the change reviews it and writes `.fatura-agent-gates/<branch>/scan.md`. Fix what it finds; if a finding is wrong, give the reason in `scan-reply.md` next to it and run it again. Never edit `scan.md` or the records yourself.
2. `bash scripts/agent-gates/gate.sh uat-evidence -- <cmd...>` for each test, then `bash scripts/agent-gates/gate.sh uat` (with `uat.md`)
3. `bash scripts/agent-gates/gate.sh check` (`go vet` for this machine and for Windows)

Release / tag builds follow `.cursor/rules/release-and-ci.mdc`. Never commit secrets, certificates, or local SQLite data.
