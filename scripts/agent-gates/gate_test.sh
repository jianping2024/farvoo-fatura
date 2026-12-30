#!/usr/bin/env bash
# Tests of the commit gate, in a throwaway repository with stand-ins for go and the reviewer. Run it after changing the gate.
set -euo pipefail
SRC="$(cd "$(dirname "$0")/../.." && pwd)"
T="$(mktemp -d)"; T="$(cd "$T" && pwd -P)"; trap 'rm -rf "$T"' EXIT
unset GIT_DIR GIT_INDEX_FILE GIT_WORK_TREE
mkdir "$T/bin" "$T/r"
cat > "$T/bin/go" <<'G'
#!/bin/sh
[ "$1" = env ] && { echo darwin; exit; }
! grep -rqs "BROKEN-$GOOS" .
G
# Reports a line with DUP, unless the author's reply says it is needed. $T/ai makes it fail or skip files.
cat > "$T/bin/claude" <<'G'
#!/bin/bash
in="$(cat)"; mode="$(cat "$AI_MODE" 2>/dev/null)"
case " $* " in *" --tools Read,Grep,Glob "*) ;; *) exit 9;; esac
[ "$mode" != down ] || { echo '{"is_error":true,"result":"not logged in"}'; exit 1; }
[ "$mode" != text ] || { echo '{"is_error":false,"result":"looks fine"}'; exit 0; }
files="$(sed -n '/^# 改动的文件/,/^# diff/p' <<< "$in" | grep ^apps/)"; [ "$mode" != skip ] || files=
found='[]'; if grep -q '^+.*DUP' <<< "$in" && ! grep -q '^needed' <<< "$in"; then found='[{"file":"a","line":1,"problem":"twice","fix":"one"}]'; fi
jq -nc --arg f "$files" --argjson x "$found" '{is_error:false,structured_output:{files:($f/"\n"|map(select(.!="")|{path:.,checked:"c"})),callers:[],findings:$x}}'
G
chmod +x "$T/bin/go" "$T/bin/claude"; export AI_MODE="$T/ai" PATH="$T/bin:$PATH" GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@t GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@t
cd "$T/r"; git init -q; git symbolic-ref HEAD refs/heads/main
mkdir -p scripts apps/fiscal-agent; cp -R "$SRC/.githooks" .; cp -R "$SRC/scripts/agent-gates" scripts/
F=apps/fiscal-agent/a.go
echo 1 > $F; echo 2 > apps/fiscal-agent/b.go; echo 1 > apps/fiscal-agent/VERSION; echo .fatura-agent-gates/ > .gitignore
git add -A; git commit -qm base
g() { bash "$T/r/scripts/agent-gates/gate.sh" "$@"; }
bad=0
yes() { local n="$1"; shift; if "$@" >"$T/out" 2>&1; then echo "PASS $n"; else echo "FAIL $n"; cat "$T/out"; bad=1; fi; }
no() { local n="$1"; shift; if "$@" >"$T/out" 2>&1; then echo "FAIL $n: went through"; bad=1; else echo "PASS $n"; fi; }
blocked() { local n="$1"; shift; if "$@" >"$T/out" 2>&1 || ! grep -q "提交被拦截" "$T/out"; then echo "FAIL $n"; cat "$T/out"; bad=1; else echo "PASS $n"; fi; }
reports() { local d=".fatura-agent-gates/$(git rev-parse --abbrev-ref HEAD | sed 's,/,__,g')"; mkdir -p "$d"
  printf '## 测试项\n- a 通过\n' > "$d/uat.md"; }
all() { reports; g scan && g uat-evidence -- true && g uat && g check; }

g install >/dev/null
git switch -qc feat/x
echo x >> $F; git add $F
blocked "plain commit" git commit -m x
blocked "git -c" git -c a.b=c commit -m x
blocked "git --no-pager" git --no-pager commit -m x
echo 'git commit -m x' > "$T/c.sh"; blocked "from a script" sh "$T/c.sh"
blocked "no node, no hook of an AI tool needed" env PATH="$T/bin:/usr/bin:/bin" git commit -m x
for m in down text skip; do echo $m > "$T/ai"; no "review: $m" g scan; blocked "commit after review: $m" git commit -m x; done; rm "$T/ai"
echo DUP >> $F; git add $F; no "review finds something" g scan
blocked "commit with a finding" git commit -m x
echo needed > .fatura-agent-gates/feat__x/scan-reply.md; yes "review accepts the reply" g scan
rm .fatura-agent-gates/feat__x/scan-reply.md; git show HEAD:$F > $F; echo x >> $F; git add $F
yes "all checks" all
echo y >> $F
no "check with unstaged changes" g check
yes "the checked content, other changes left out" git commit -m x
git add $F
blocked "records of the old content" git commit -m x
reports; g scan >/dev/null
no "old evidence" g uat
no "a failed test" g uat-evidence -- test -e "$T/fixed"
no "failed test counts" g uat
: > "$T/fixed"; yes "the same test passes now" g uat-evidence -- test -e "$T/fixed"
yes "last run counts" g uat
rm "$T/fixed"; no "fails again" g uat-evidence -- test -e "$T/fixed"
g check >/dev/null; blocked "a later failure takes it back" git commit -m x
no "a command that does not exist" g uat-evidence -- nosuchcommand
: > "$T/fixed"; g uat-evidence -- test -e "$T/fixed" >/dev/null; yes "passes again" g uat
no "a test that changes the product" g uat-evidence -- sh -c "echo z >> $F"
git checkout -q $F
yes "commit" git commit -m y
echo BROKEN-windows > apps/fiscal-agent/w.go; git add -A; no "broken for Windows only" g check
git rm -qf apps/fiscal-agent/w.go; git rm -q apps/fiscal-agent/b.go
blocked "only a deletion" git commit -m x
yes "deletion checked" all; yes "deletion" git commit -m x
echo n > n.md; git add n.md; yes "documents only" git commit -m docs
echo 2 > apps/fiscal-agent/VERSION; yes "version only" git commit -qam version
git switch -q main; yes "merge of checked content" git merge --no-ff -q feat/x -m m
git worktree add -q -b feat/w "$T/w" main; cd "$T/w"
echo w >> $F; git add $F; blocked "in a worktree" git commit -m w
yes "checks in a worktree" all; yes "commit in a worktree" git commit -m w; cd "$T/r"
git switch -qc feat/other; echo o > apps/fiscal-agent/o.go; git add -A; all >/dev/null; git commit -qm o
blocked "merge that makes new content" git merge --no-ff -q feat/w -m m
yes "new content checked" all; yes "then the merge" git commit -qm m
[[ $bad = 0 ]] && echo "all passed"; exit $bad
