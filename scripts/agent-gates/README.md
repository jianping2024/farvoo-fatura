# Agent delivery gates（farvoo-fatura）

**唯一执行入口：** `bash scripts/agent-gates/gate.sh <cmd>`  
**策略说明：** 根目录 `AGENTS.md` + `.cursor/rules/*`。

## 门禁流程

| 时机 | 命令 | 说明 |
|---|---|---|
| 清冗余后 | `gate.sh scan` | 校验 `.fatura-agent-gates/<branch>/scan.md`（需含 `## 改动文件`、`## 共用组件调用方`、`## 发现与处理`） |
| 实测记录 | `gate.sh uat-evidence -- <cmd...>` | 执行命令并追加 `exit=N` 到 `uat.md` 的 `## 证据` |
| 实测确认 | `gate.sh uat` | 校验 `uat.md`（`## 测试项` + `## 证据` 均通过且无非零 `exit=`） |
| commit 前 | `gate.sh check` | 在 `apps/fiscal-agent` 跑 `go vet ./...` 并记录标记 |
| 查看状态 | `gate.sh status` | 查看当前分支指纹与各标记状态 |

- 标记目录：`.fatura-agent-gates/<branch>/`（已 gitignore；按 `apps/` 下产品树指纹失效）。
- 仅改动 `docs/` / `.cursor/` 等非产品文件时不拦截 commit。
- `git push` 不额外强制整仓交叉编译；发版/打 tag 时按 `.cursor/rules/release-and-ci.mdc` 执行。

## 钩子

| 工具 | 配置 |
|---|---|
| Claude Code | `.claude/settings.json` → `gate.sh hook-commit` / `hook-push` |
| Codex | `.codex/hooks.json` → `gate.sh hook-commit` / `hook-push`（首次在 `/hooks` 里 review + trust） |
| Cursor | `.cursor/hooks.json` → `.cursor/hooks/fatura-gate-shell.sh` → 同一 `gate.sh` |
