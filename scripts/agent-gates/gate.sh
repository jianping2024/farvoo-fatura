#!/usr/bin/env bash
# farvoo-fatura delivery gates — shared by Claude Code, Codex and Cursor.
# Policy: AGENTS.md + scripts/agent-gates/README.md.
#
#   gate.sh scan                       validate scan.md, record redundancy marker
#   gate.sh uat-evidence -- <cmd...>   run command, append `exit=N` under ## 证据
#   gate.sh uat                        validate uat.md (## 测试项 + ## 证据)
#   gate.sh check                      go vet ./... in apps/fiscal-agent
#   gate.sh status
#   gate.sh hook-commit | hook-push    (stdin: PreToolUse / Cursor hook JSON)
#
# Block contract: exit 2 + reason on stderr.
set -euo pipefail

ROOT="$(git -C "${CLAUDE_PROJECT_DIR:-$PWD}" rev-parse --show-toplevel)"
PRODUCT_PATHS_RE='^apps/'

bind_root() {
  ROOT="$1"
  cd "$ROOT"
  BRANCH="$(git rev-parse --abbrev-ref HEAD)"
  GATE_DIR="$ROOT/.fatura-agent-gates/${BRANCH//\//__}"
}
bind_root "$ROOT"

rebind_root_from_command() {
  local command="$1" dir="" toplevel=""
  if [[ "$command" =~ git[[:space:]]+-C[[:space:]]+[\"\']?([^\"\'[:space:]]+) ]]; then
    dir="${BASH_REMATCH[1]}"
  elif [[ "$command" =~ (^|[\;\&\|[:space:]])cd[[:space:]]+[\"\']?([^\"\'[:space:]\;\&\|]+) ]]; then
    dir="${BASH_REMATCH[2]}"
  else
    return 0
  fi
  dir="${dir/#\~/$HOME}"
  toplevel="$(git -C "$dir" rev-parse --show-toplevel 2>/dev/null)" || return 0
  [[ -n "$toplevel" ]] && bind_root "$toplevel"
}

hash_product_tree() {
  node -e '
const fs = require("fs");
const crypto = require("crypto");
const { execFileSync } = require("child_process");
const hashBlob = (buf) => crypto.createHash("sha1").update(`blob ${buf.length}\0`).update(buf).digest("hex");
const paths = [...new Set(execFileSync("git", ["ls-files", "-c", "-o", "--exclude-standard", "-z", "--", "apps"]).toString("utf8").split("\0").filter(Boolean))];
const entries = [];
for (const path of paths) {
  let st; try { st = fs.lstatSync(path); } catch { continue; }
  if (st.isDirectory()) continue;
  const isLink = st.isSymbolicLink();
  const mode = isLink ? "120000" : (st.mode & 0o111) ? "100755" : "100644";
  const buf = isLink ? Buffer.from(fs.readlinkSync(path), "utf8") : fs.readFileSync(path);
  entries.push({ path, line: `${mode} ${hashBlob(buf)} 0\t${path}\n` });
}
entries.sort((a, b) => Buffer.compare(Buffer.from(a.path), Buffer.from(b.path)));
process.stdout.write(hashBlob(Buffer.from(entries.map((e) => e.line).join(""), "utf8")) + "\n");
'
}

base_ref() { git merge-base main HEAD 2>/dev/null || git rev-parse HEAD; }

changed_product_files() {
  {
    git diff --name-only "$(base_ref)"
    git ls-files --others --exclude-standard
  } | grep -E "$PRODUCT_PATHS_RE" | sort -u | while IFS= read -r f; do
    [[ -e "$f" ]] && echo "$f"
  done || true
}

marker_ok() { [[ -f "$GATE_DIR/$1.sha" && "$(cat "$GATE_DIR/$1.sha")" == "$2" ]]; }
record_marker() { mkdir -p "$GATE_DIR"; printf '%s\n' "$2" > "$GATE_DIR/$1.sha"; }

fail() { printf '%s\n' "$1" >&2; exit 2; }

read_hook_command() {
  node -e '
const fs = require("fs");
let raw = "";
try { raw = fs.readFileSync(0, "utf8"); } catch {}
try {
  const j = JSON.parse(raw || "{}");
  process.stdout.write(String(j.tool_input?.command ?? j.command ?? ""));
} catch {}
'
}

cmd_scan() {
  local report="$GATE_DIR/scan.md"
  [[ -f "$report" ]] || fail "缺少清冗余报告：$report（需含「## 改动文件」「## 共用组件调用方」「## 发现与处理」三节）"
  grep -q '^## 改动文件' "$report" || fail "scan.md 缺少「## 改动文件」"
  grep -q '^## 共用组件调用方' "$report" || fail "scan.md 缺少「## 共用组件调用方」"
  grep -q '^## 发现与处理' "$report" || fail "scan.md 缺少「## 发现与处理」"
  local fp
  fp="$(hash_product_tree)"
  record_marker scan "$fp"
  echo "清冗余标记已记录（指纹 ${fp:0:12}）"
}

cmd_uat_evidence() {
  if [[ "${1:-}" == "--" ]]; then shift; fi
  [[ $# -gt 0 ]] || fail "用法：gate.sh uat-evidence -- <cmd...>"
  mkdir -p "$GATE_DIR"
  local report="$GATE_DIR/uat.md"
  if [[ ! -f "$report" ]]; then
    cat > "$report" <<'EOF'
# UAT

## 测试项

（先写测试项，再记证据）

## 证据

EOF
  elif ! grep -q '^## 证据' "$report"; then
    printf '\n## 证据\n\n' >> "$report"
  fi
  local rc=0
  "$@" || rc=$?
  local ts
  ts="$(date -u '+%Y-%m-%dT%H:%M:%SZ')"
  printf -- '- %s `%s` exit=%d\n' "$ts" "$*" "$rc" >> "$report"
  echo "已追加证据：exit=$rc ← $*"
  return "$rc"
}

cmd_uat() {
  local report="$GATE_DIR/uat.md"
  [[ -f "$report" ]] || fail "缺少实测报告：$report（需含「## 测试项」「## 证据」）"
  grep -q '^## 测试项' "$report" || fail "uat.md 缺少「## 测试项」"
  grep -q '^## 证据' "$report" || fail "uat.md 缺少「## 证据」"
  local evidence
  evidence="$(awk '/^## 证据/{flag=1;next} /^## /{flag=0} flag' "$report")"
  grep -q 'exit=0' <<< "$evidence" || fail "uat.md 的「## 证据」缺少 exit=0 记录"
  if grep -qE 'exit=[1-9][0-9]*' <<< "$evidence"; then
    fail "uat.md 的「## 证据」存在非零 exit="
  fi
  if awk '/^## 测试项/{flag=1;next} /^## /{flag=0} flag' "$report" | grep -qiE '\b(fail|未通过)\b'; then
    fail "uat.md 的「## 测试项」仍有 fail / 未通过"
  fi
  local fp
  fp="$(hash_product_tree)"
  record_marker uat "$fp"
  echo "实测标记已记录（指纹 ${fp:0:12}）"
}

cmd_check() {
  (cd "$ROOT/apps/fiscal-agent" && go vet ./...)
  local fp
  fp="$(hash_product_tree)"
  record_marker check "$fp"
  echo "检查标记已记录（go vet ./..., 指纹 ${fp:0:12}）"
}

cmd_status() {
  local fp
  fp="$(hash_product_tree)"
  echo "branch=$BRANCH fingerprint=${fp:0:12}"
  for m in scan uat check; do
    if marker_ok "$m" "$fp"; then
      echo "  $m: ok"
    else
      echo "  $m: missing/stale"
    fi
  done
  local changed
  changed="$(changed_product_files)"
  if [[ -n "$changed" ]]; then
    echo "changed product files:"
    printf '%s\n' "$changed" | sed 's/^/  /'
  else
    echo "changed product files: (none)"
  fi
}

cmd_hook_commit() {
  local cmd
  cmd="$(read_hook_command)"
  rebind_root_from_command "$cmd"
  [[ "$cmd" =~ (^|[\;\&\|[:space:]])git([[:space:]]+-C[[:space:]]+[^[:space:]]+)?[[:space:]]+commit([[:space:]]|$) ]] || exit 0
  if [[ -z "$(changed_product_files)" ]]; then
    exit 0
  fi
  local fp
  fp="$(hash_product_tree)"
  marker_ok scan "$fp" || fail "commit 被拦截：请先完成清冗余并跑 bash scripts/agent-gates/gate.sh scan"
  marker_ok uat "$fp" || fail "commit 被拦截：请先完成实测并跑 bash scripts/agent-gates/gate.sh uat"
  marker_ok check "$fp" || fail "commit 被拦截：请先跑 bash scripts/agent-gates/gate.sh check（go vet ./...）"
  exit 0
}

cmd_hook_push() {
  exit 0
}

case "${1:-}" in
  scan) cmd_scan ;;
  uat-evidence) shift; cmd_uat_evidence "$@" ;;
  uat) cmd_uat ;;
  check) cmd_check ;;
  status) cmd_status ;;
  hook-commit) cmd_hook_commit ;;
  hook-push) cmd_hook_push ;;
  *)
    echo "用法：bash scripts/agent-gates/gate.sh scan|uat-evidence|uat|check|status" >&2
    exit 2
    ;;
esac
