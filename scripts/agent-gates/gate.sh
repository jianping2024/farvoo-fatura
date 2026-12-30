#!/usr/bin/env bash
# Commit gate of farvoo-fatura: a commit that changes the product (apps/) needs an independent redundancy
# review, test evidence and go vet for exactly the content being committed. Git itself asks, through .githooks, so it is
# the same for every tool and person. How to use it: scripts/agent-gates/README.md.
#
#   gate.sh install                    turn the hooks on in this clone (once)
#   gate.sh scan                       an AI that did not write the change reviews it; findings block
#   gate.sh uat-evidence -- <cmd...>   run a test and keep its result; the last run of each command counts
#   gate.sh uat                        check uat.md and the evidence
#   gate.sh check                      go vet for this machine and for Windows
#   gate.sh status
#   gate.sh verify                     called by the hooks
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
# Version and release notes carry no code and have their own release checks (validate-fiscal-agent-release.sh).
PRODUCT=(apps ':(exclude)apps/fiscal-agent/VERSION' ':(exclude)apps/fiscal-agent/RELEASE_NOTES.md')
BRANCH="$(git rev-parse --abbrev-ref HEAD)"
REPORTS=".fatura-agent-gates/${BRANCH//\//__}"
# In the common git dir: what was checked in a worktree counts when it is merged in the main checkout.
RECORDS="$(cd "$(git rev-parse --git-common-dir)" && pwd)/agent-gates"

fail() { printf '%s\n' "$1" >&2; exit 1; }

# content_id is the ONLY identity of what is checked and committed: the staged product files.
content_id() { git ls-files -s -- "${PRODUCT[@]}" | git hash-object --stdin; }

# Checks run on the files on disk, the commit takes the staged ones: they must be the same.
need_all_staged() {
  git diff --quiet -- "${PRODUCT[@]}" && [[ -z "$(git ls-files -o --exclude-standard -- "${PRODUCT[@]}")" ]] ||
    fail "apps/ 有还没 git add 的改动：先全部暂存，检查的内容才等于要提交的内容"
}

record() { mkdir -p "$RECORDS/$ID" && : > "$RECORDS/$ID/$1" && echo "已记录 $1（${ID:0:12}）"; }

cmd_install() {
  git config core.hooksPath .githooks
  echo "已启用：git commit / git merge 会先检查门禁"
}

REVIEW_SCHEMA='{"type":"object","required":["files","callers","findings"],"properties":{
"files":{"type":"array","items":{"type":"object","required":["path","checked"],"properties":{"path":{"type":"string"},"checked":{"type":"string","minLength":1}}}},
"callers":{"type":"array","items":{"type":"string"}},
"findings":{"type":"array","items":{"type":"object","required":["file","line","problem","fix"],"properties":{"file":{"type":"string"},"line":{"type":"integer"},"problem":{"type":"string"},"fix":{"type":"string"}}}}}}'

# The script starts the reviewer and keeps its verdict, so the author of the change has no part in it: a new
# session with read-only tools and none of the user's or project's instructions.
cmd_scan() {
  local report="$REPORTS/scan.md" reply="$REPORTS/scan-reply.md" files answer review skipped
  files="$(git diff --cached --name-only --no-renames HEAD -- "${PRODUCT[@]}")"
  [[ -n "$files" ]] || { echo "没有要审查的 apps/ 改动"; return 0; }
  echo "独立审查中，通常要几分钟……"
  answer="$({
    cat scripts/agent-gates/review.md
    printf '\n# 改动的文件\n\n%s\n\n# diff\n\n' "$files"
    git diff --cached --no-renames HEAD -- "${PRODUCT[@]}"
    printf '\n# 上一次的审查报告\n\n'; cat "$report" 2>/dev/null || true
    printf '\n# 作者的回复\n\n'; cat "$reply" 2>/dev/null || true
  } | claude -p --restricted --safe-mode --strict-mcp-config --tools Read,Grep,Glob --no-session-persistence \
    --output-format json --json-schema "$REVIEW_SCHEMA")" || true
  review="$(jq -ce 'select(.is_error == false) | .structured_output | objects' <<< "$answer" 2>/dev/null)" ||
    fail "审查没有完成，不算通过：$(jq -r '.result // "没有返回结果"' <<< "$answer" 2>/dev/null || echo "$answer")"$'\n'"登录过期就运行：claude auth login"
  skipped="$(comm -23 <(sort <<< "$files") <(jq -r '.files[].path' <<< "$review" | sort))"
  [[ -z "$skipped" ]] || fail "审查漏了这些文件，请重跑："$'\n'"$skipped"
  need_all_staged
  [[ "$(content_id)" == "$ID" ]] || fail "审查过程中 apps/ 变了，这次结果不算"
  mkdir -p "$REPORTS"
  jq -r --arg id "${ID:0:12}" '"# 独立审查（\($id)）", "", "## 改动文件", "", (.files[] | "- \(.path)：\(.checked)"),
    "", "## 共用组件调用方", "", (if .callers == [] then "- 无" else .callers[] | "- \(.)" end),
    "", "## 发现与处理", "", (if .findings == [] then "- 没有发现问题" else .findings[] | "- \(.file):\(.line) \(.problem)\n  - 建议：\(.fix)" end)' <<< "$review" > "$report"
  sed -n '/^## 发现与处理/,$p' "$report"
  if [[ "$(jq '.findings | length' <<< "$review")" != 0 ]]; then
    rm -f "$RECORDS/$ID/scan"
    fail "审查发现问题，提交前要处理：改好后重新 git add 再跑；认为不用改，就把理由写进 $reply 再跑，由审查员判断"
  fi
  record scan
}

cmd_uat_evidence() {
  [[ "${1:-}" != "--" ]] || shift
  [[ $# -gt 0 ]] || fail "用法：gate.sh uat-evidence -- <cmd...>"
  local rc=0 text="$*"
  "$@" || rc=$?
  [[ $rc -ne 126 && $rc -ne 127 ]] || fail "命令没跑起来（exit=$rc），不记录：$text"
  need_all_staged
  [[ "$(content_id)" == "$ID" ]] || fail "测试过程中 apps/ 变了，这次结果不算"
  mkdir -p "$RECORDS/$ID"
  [[ $rc -eq 0 ]] || rm -f "$RECORDS/$ID/uat"
  printf '%s\t%s\t%s\n' "$rc" "$(date -u '+%Y-%m-%dT%H:%M:%SZ')" "$(printf '%s' "$text" | tr '\t\n' '  ')" >> "$RECORDS/$ID/evidence"
  echo "已记录证据：exit=$rc ← $text"
  return "$rc"
}

cmd_uat() {
  grep -q "^## 测试项" "$REPORTS/uat.md" 2>/dev/null || fail "$REPORTS/uat.md 缺少「## 测试项」"
  ! grep -qiwE 'fail|未通过' "$REPORTS/uat.md" || fail "$REPORTS/uat.md 仍有 fail / 未通过"
  local evidence="$RECORDS/$ID/evidence" failed
  [[ -s "$evidence" ]] || fail "这份代码还没有测试证据（代码一变，旧证据作废）：gate.sh uat-evidence -- <cmd...>"
  failed="$(awk -F'\t' '{last[$3]=$1} END {for (c in last) if (last[c] != 0) print "  " c}' "$evidence")"
  [[ -z "$failed" ]] || fail "这些测试最后一次没通过，修好后重跑："$'\n'"$failed"
  record uat
}

cmd_check() {
  local os
  for os in "$(go env GOHOSTOS)" windows; do
    (cd apps/fiscal-agent && GOOS=$os go vet ./...) || fail "go vet 没通过（$os）"
  done
  record check
}

cmd_status() {
  local s
  echo "branch=$BRANCH content=${ID:0:12} hooks=$(git config core.hooksPath || echo '未启用，先跑 gate.sh install')"
  for s in scan uat check; do
    if [[ -f "$RECORDS/$ID/$s" ]]; then echo "  $s: ok"; else echo "  $s: 缺"; fi
  done
}

cmd_verify() {
  ! git diff --cached --quiet HEAD -- "${PRODUCT[@]}" || return 0
  local s missing=""
  for s in scan uat check; do [[ -f "$RECORDS/$ID/$s" ]] || missing="$missing $s"; done
  [[ -z "$missing" ]] || fail "提交被拦截：要提交的 apps/ 内容还没通过$missing（见 scripts/agent-gates/README.md）"
}

ID="$(content_id)"
case "${1:-}" in
  install | status | verify) "cmd_$1" ;;
  scan | uat | check) need_all_staged; "cmd_$1" ;;
  uat-evidence) need_all_staged; shift; cmd_uat_evidence "$@" ;;
  *) fail "用法：bash scripts/agent-gates/gate.sh install|scan|uat-evidence|uat|check|status" ;;
esac
