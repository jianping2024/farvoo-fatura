# AGENTS.md

Guidance for AI coding agents in `farvoo-fatura`.

## Stack & Layout

- Go fiscal & print agent: `apps/fiscal-agent` (`farvoo-fiscal-agent`)
- Rules: `.cursor/rules/*`
- Shared delivery gates: `scripts/agent-gates/gate.sh` (see [`scripts/agent-gates/README.md`](./scripts/agent-gates/README.md))

## Checks (commit gate)

Before any product `git commit` touching `apps/`:

1. `bash scripts/agent-gates/gate.sh scan` (after redundancy scan in `.fatura-agent-gates/<branch>/scan.md`)
2. `bash scripts/agent-gates/gate.sh uat-evidence -- <cmd...>` then `bash scripts/agent-gates/gate.sh uat`
3. `bash scripts/agent-gates/gate.sh check` (`go vet ./...` in `apps/fiscal-agent`)

Release / tag builds follow `.cursor/rules/release-and-ci.mdc`. Never commit secrets, certificates, or local SQLite data.
