# 提交门禁（farvoo-fatura）

改了 `apps/` 的提交，要先对**正要提交的内容**做完三项检查。由 Git 自带的钩子（`.githooks/`）拦截，所以用哪个工具、怎么写命令都一样，人手动提交也一样。

**每台电脑启用一次：** `bash scripts/agent-gates/gate.sh install`

## 流程

先 `git add` 全部 `apps/` 改动，再跑：

| 命令 | 说明 |
|---|---|
| `gate.sh scan` | 检查 `.fatura-agent-gates/<分支>/scan.md`，要有 `## 改动文件`、`## 共用组件调用方`、`## 发现与处理` |
| `gate.sh uat-evidence -- <命令>` | 跑一个测试并记下结果；同一条命令以最后一次为准 |
| `gate.sh uat` | 检查 `uat.md`（要有 `## 测试项`）和测试证据 |
| `gate.sh check` | `go vet`，本机和 Windows 各一次 |
| `gate.sh status` | 看还缺哪项 |

## 规则

- 记录跟着内容走：`apps/` 的内容一变，三项都要重做；内容没变，合并到 `main` 不用重做。
- 记录存在 `.git/agent-gates/`，各个 worktree 共用。命令写错导致的失败记录，删掉里面对应内容编号的 `evidence` 再重跑。
- 只改文档、只改 `VERSION` 和 `RELEASE_NOTES.md` 不拦；发版另有 `validate-fiscal-agent-release.sh`。

## 拦不住的

- `git commit --no-verify`，以及 `git cherry-pick`、`git rebase`（Git 不对它们跑这个钩子）。推送后由 GitHub 的 `fiscal-agent-ci.yml` 再查一遍。
- 报告写得对不对：脚本只看有没有写。

改了门禁后跑 `bash scripts/agent-gates/gate_test.sh`。
