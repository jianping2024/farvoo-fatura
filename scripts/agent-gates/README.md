# 提交门禁（farvoo-fatura）

改了 `apps/` 的提交，要先对**正要提交的内容**做完三项检查。由 Git 自带的钩子（`.githooks/`）拦截，所以用哪个工具、怎么写命令都一样，人手动提交也一样。

**每台电脑启用一次：** `bash scripts/agent-gates/gate.sh install`

## 流程

先 `git add` 全部 `apps/` 改动，再跑：

| 命令 | 说明 |
|---|---|
| `gate.sh scan` | 清冗余：由没参与写代码的 AI 审查，报告在 `.fatura-agent-gates/<分支>/scan.md` |
| `gate.sh uat-evidence -- <命令>` | 跑一个测试并记下结果；同一条命令以最后一次为准 |
| `gate.sh uat` | 检查 `uat.md`（要有 `## 测试项`）和测试证据 |
| `gate.sh check` | `go vet`，本机和 Windows 各一次 |
| `gate.sh status` | 看还缺哪项 |

## 清冗余怎么审

- 脚本自己启动一个全新的 Claude 会话来审，只给只读工具和这次改动，不带写代码那边的对话和说明。要求写在 `review.md`。
- 查四件事：重复、残留、补丁、漏改的调用方。改动的文件少列一个都不算数。
- 有问题就提交不了：改掉后重新 `git add` 再跑。认为它说错了，把理由写进同目录的 `scan-reply.md` 再跑，由审查员去代码里核实后决定。
- 审查没跑成（断网、登录过期、没有结论）不算通过。
- 需要 `claude` 命令已登录（`claude auth login`）和 `jq`。每次审查会用掉 Claude 的额度。

## 规则

- 记录跟着内容走：`apps/` 的内容一变，三项都要重做；内容没变，合并到 `main` 不用重做。
- 记录存在 `.git/agent-gates/`，各个 worktree 共用。命令写错导致的失败记录，删掉里面对应内容编号的 `evidence` 再重跑。
- 只改文档、只改 `VERSION` 和 `RELEASE_NOTES.md` 不拦；发版另有 `validate-fiscal-agent-release.sh`。

## 拦不住的

- `git commit --no-verify`，以及 `git cherry-pick`、`git rebase`（Git 不对它们跑这个钩子）。推送后由 GitHub 的 `fiscal-agent-ci.yml` 再查一遍。
- 审查员也会看漏或看错；`uat.md` 写得对不对，脚本只看有没有写。

改了门禁后跑 `bash scripts/agent-gates/gate_test.sh`。
