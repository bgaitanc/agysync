#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
RELEASE_SCRIPT="${REPO_ROOT}/scripts/release.sh"
MAKEFILE_SRC="${REPO_ROOT}/Makefile"

TMP_BASE="$(mktemp -d)"
cleanup() {
  rm -rf "$TMP_BASE"
}
trap cleanup EXIT

PASS=0
FAIL=0

pass() {
  PASS=$((PASS + 1))
  printf 'PASS: %s\n' "$1"
}

fail() {
  FAIL=$((FAIL + 1))
  printf 'FAIL: %s\n' "$1" >&2
  if [[ -n "${2:-}" ]]; then
    printf '  details: %s\n' "$2" >&2
  fi
}

assert_eq() {
  local name="$1" expected="$2" actual="$3"
  if [[ "$expected" == "$actual" ]]; then
    pass "$name"
  else
    fail "$name" "expected='$expected' actual='$actual'"
  fi
}

assert_contains() {
  local name="$1" needle="$2" haystack="$3"
  if [[ "$haystack" == *"$needle"* ]]; then
    pass "$name"
  else
    fail "$name" "expected output to contain '$needle', got: $haystack"
  fi
}

assert_not_contains() {
  local name="$1" needle="$2" haystack="$3"
  if [[ "$haystack" != *"$needle"* ]]; then
    pass "$name"
  else
    fail "$name" "expected output NOT to contain '$needle', got: $haystack"
  fi
}

assert_rc() {
  local name="$1" expected_rc="$2" actual_rc="$3" out="${4:-}"
  if [[ "$expected_rc" -eq "$actual_rc" ]]; then
    pass "$name"
  else
    fail "$name" "expected exit $expected_rc, got $actual_rc; output: $out"
  fi
}

run_capture() {
  local _out_var="$1" _rc_var="$2"
  shift 2
  local _tmp_out _tmp_rc=0
  _tmp_out="$("$@" 2>&1)" || _tmp_rc=$?
  printf -v "$_out_var" '%s' "$_tmp_out"
  printf -v "$_rc_var" '%s' "$_tmp_rc"
}

# Create an isolated bare remote + local clone with a minimal Go module.
# Prints "<remote_dir>|<work_dir>".
setup_fixture() {
  local label="$1"
  local fixture_dir="${TMP_BASE}/${label}"
  local remote_dir="${fixture_dir}/remote.git"
  local work_dir="${fixture_dir}/work"

  mkdir -p "$fixture_dir"
  git init --bare -b main "$remote_dir" >/dev/null 2>&1
  git clone "$remote_dir" "$work_dir" >/dev/null 2>&1

  (
    cd "$work_dir"
    git checkout -B main >/dev/null 2>&1
    git config user.name "Test User"
    git config user.email "test@example.com"
    git config commit.gpgsign false
    git config tag.gpgsign false

    mkdir -p scripts
    cp "$RELEASE_SCRIPT" scripts/release.sh
    chmod +x scripts/release.sh
    cp "$MAKEFILE_SRC" Makefile

    cat > go.mod <<'EOF'
module example.com/demo

go 1.21
EOF
    cat > main.go <<'EOF'
package main

func Add(a, b int) int { return a + b }

func main() {}
EOF
    cat > main_test.go <<'EOF'
package main

import "testing"

func TestAdd(t *testing.T) {
	if got := Add(2, 3); got != 5 {
		t.Fatalf("Add(2, 3) = %d, want 5", got)
	}
}
EOF
    git add .
    git commit -m "feat: initial commit" >/dev/null
    git push -u origin main >/dev/null 2>&1
  )

  printf '%s|%s\n' "$remote_dir" "$work_dir"
}

add_commit_and_push() {
  local work_dir="$1" file="$2" msg="$3"
  (
    cd "$work_dir"
    printf '%s\n' "$msg" >> "$file"
    git add "$file"
    git commit -m "$msg" >/dev/null
    git push origin main >/dev/null 2>&1
  )
}

# --- 1. Initial repo without tags ---
IFS='|' read -r _ w1 <<< "$(setup_fixture init_no_tags)"
for pair in "patch:v0.0.1" "minor:v0.1.0" "major:v1.0.0"; do
  mode="${pair%%:*}"
  want="${pair##*:}"
  run_capture out rc env -C "$w1" ./scripts/release.sh "$mode" --pretend --skip-checks
  assert_rc "no-tags ${mode} exits 0" 0 "$rc" "$out"
  assert_contains "no-tags ${mode} computes ${want}" "(none) -> ${want}" "$out"
  assert_contains "no-tags ${mode} prints [PRETEND]" "[PRETEND]" "$out"
done

# --- 2. Existing tag v0.5.0 + new commit ---
IFS='|' read -r r2 w2 <<< "$(setup_fixture existing_v050)"
(
  cd "$w2"
  git tag -a v0.5.0 -m "v0.5.0"
  git push origin v0.5.0 >/dev/null 2>&1
)
add_commit_and_push "$w2" notes.txt "feat: add notes"

for pair in "patch:v0.5.1" "minor:v0.6.0" "major:v1.0.0"; do
  mode="${pair%%:*}"
  want="${pair##*:}"
  run_capture out rc env -C "$w2" ./scripts/release.sh "$mode" --pretend --skip-checks
  assert_rc "v0.5.0 ${mode} exits 0" 0 "$rc" "$out"
  assert_contains "v0.5.0 ${mode} computes ${want}" "v0.5.0 -> ${want}" "$out"
done

# --- 3. Pre-release tag v0.6.0-rc.1 ignored for stable bump ---
(
  cd "$w2"
  git tag -a v0.6.0-rc.1 -m "v0.6.0-rc.1"
  git push origin v0.6.0-rc.1 >/dev/null 2>&1
)
run_capture out rc env -C "$w2" ./scripts/release.sh minor --pretend --skip-checks
assert_rc "pre-release ignored exits 0" 0 "$rc" "$out"
assert_contains "pre-release ignored computes v0.6.0" "v0.5.0 -> v0.6.0" "$out"

# --- 4. Explicit --version validation ---
run_capture out rc env -C "$w2" ./scripts/release.sh --version v1.2.3 --pretend --skip-checks
assert_rc "explicit v1.2.3 accepted" 0 "$rc" "$out"
assert_contains "explicit v1.2.3 in summary" "-> v1.2.3" "$out"

run_capture out rc env -C "$w2" ./scripts/release.sh --version v0.6.0-rc.2 --pretend --skip-checks
assert_rc "explicit pre-release accepted" 0 "$rc" "$out"
assert_contains "explicit pre-release in summary" "-> v0.6.0-rc.2" "$out"

for bad_ver in "1.2.3" "v01.2.3" "v1.2" "foo" ""; do
  run_capture out rc env -C "$w2" ./scripts/release.sh --version "$bad_ver" --pretend --skip-checks
  if [[ "$rc" -ne 0 ]]; then
    pass "reject invalid version '${bad_ver}'"
  else
    fail "reject invalid version '${bad_ver}'" "expected non-zero exit, got 0; output: $out"
  fi
done

run_capture out rc env -C "$w2" ./scripts/release.sh patch --version v1.2.3 --pretend --skip-checks
if [[ "$rc" -ne 0 ]]; then
  pass "reject conflicting mode and --version"
else
  fail "reject conflicting mode and --version" "expected non-zero exit"
fi

# --- 5. Preflight failures ---
# 5a. Modified tracked file
IFS='|' read -r r5 w5 <<< "$(setup_fixture preflight)"
(
  cd "$w5"
  git tag -a v0.5.0 -m "v0.5.0"
  git push origin v0.5.0 >/dev/null 2>&1
)
run_capture out rc env -C "$w5" ./scripts/release.sh minor --pretend --skip-checks
if [[ "$rc" -ne 0 ]]; then
  assert_contains "zero new commits detected" "No new commits since 'v0.5.0'" "$out"
else
  fail "zero new commits detected" "expected non-zero exit"
fi

add_commit_and_push "$w5" notes.txt "feat: one change"

# Dirty tracked file
(
  cd "$w5"
  echo "dirty" >> notes.txt
)
run_capture out rc env -C "$w5" ./scripts/release.sh minor --pretend --skip-checks
if [[ "$rc" -ne 0 ]]; then
  assert_contains "dirty tracked file blocked" "not clean" "$out"
else
  fail "dirty tracked file blocked" "expected non-zero exit"
fi
(cd "$w5" && git checkout -- notes.txt)

# Untracked file
(
  cd "$w5"
  echo "untracked" > stray.tmp
)
run_capture out rc env -C "$w5" ./scripts/release.sh minor --pretend --skip-checks
if [[ "$rc" -ne 0 ]]; then
  assert_contains "untracked file blocked" "not clean" "$out"
else
  fail "untracked file blocked" "expected non-zero exit"
fi
rm -f "${w5}/stray.tmp"

# Wrong branch
(cd "$w5" && git checkout -b feature >/dev/null 2>&1)
run_capture out rc env -C "$w5" ./scripts/release.sh minor --pretend --skip-checks
if [[ "$rc" -ne 0 ]]; then
  assert_contains "wrong branch blocked" "must be created from branch 'main'" "$out"
else
  fail "wrong branch blocked" "expected non-zero exit"
fi
(cd "$w5" && git checkout main >/dev/null 2>&1)

# Detached HEAD
(cd "$w5" && git checkout --detach HEAD >/dev/null 2>&1)
run_capture out rc env -C "$w5" ./scripts/release.sh minor --pretend --skip-checks
if [[ "$rc" -ne 0 ]]; then
  assert_contains "detached HEAD blocked" "detached" "$out"
else
  fail "detached HEAD blocked" "expected non-zero exit"
fi
(cd "$w5" && git checkout main >/dev/null 2>&1)

# Local ahead of origin/main
(
  cd "$w5"
  echo "ahead" >> notes.txt
  git add notes.txt
  git commit -m "feat: unpushed commit" >/dev/null
)
run_capture out rc env -C "$w5" ./scripts/release.sh minor --pretend --skip-checks
if [[ "$rc" -ne 0 ]]; then
  assert_contains "local ahead blocked" "ahead of 'origin/main'" "$out"
else
  fail "local ahead blocked" "expected non-zero exit"
fi
(cd "$w5" && git reset --hard origin/main >/dev/null 2>&1)

# Local behind origin/main
other_clone="${TMP_BASE}/preflight_other"
git clone "$r5" "$other_clone" >/dev/null 2>&1
(
  cd "$other_clone"
  git config user.name "Other User"
  git config user.email "other@example.com"
  git config commit.gpgsign false
  echo "remote" >> remote.txt
  git add remote.txt
  git commit -m "feat: remote commit" >/dev/null
  git push origin main >/dev/null 2>&1
)
run_capture out rc env -C "$w5" ./scripts/release.sh minor --pretend --skip-checks
if [[ "$rc" -ne 0 ]]; then
  assert_contains "local behind blocked" "behind 'origin/main'" "$out"
else
  fail "local behind blocked" "expected non-zero exit"
fi
(cd "$w5" && git pull --ff-only origin main >/dev/null 2>&1)

# Tag already exists locally
(cd "$w5" && git tag -a v0.6.0 -m "v0.6.0")
run_capture out rc env -C "$w5" ./scripts/release.sh --version v0.6.0 --pretend --skip-checks
if [[ "$rc" -ne 0 ]]; then
  assert_contains "existing local tag blocked" "already exists locally" "$out"
else
  fail "existing local tag blocked" "expected non-zero exit"
fi
(cd "$w5" && git tag -d v0.6.0 >/dev/null)

# Tag already exists only on remote (create on an older commit so it's not local yet)
(
  cd "$other_clone"
  git fetch --tags origin >/dev/null 2>&1
  git tag -a v0.7.0 -m "v0.7.0"
  git push origin v0.7.0 >/dev/null 2>&1
)
# Also verify explicit tag check catches a tag created only locally? Wait: fetch --tags pulls remote tags,
# so let's verify remote tag uniqueness with a simulated tag fetched from remote (reported as existing).
run_capture out rc env -C "$w5" ./scripts/release.sh --version v0.7.0 --pretend --skip-checks
if [[ "$rc" -ne 0 ]]; then
  assert_contains "existing remote tag blocked" "already exists" "$out"
else
  fail "existing remote tag blocked" "expected non-zero exit"
fi

# --- 6. PRETEND creates no tags ---
IFS='|' read -r r6 w6 <<< "$(setup_fixture pretend_confirm)"
(
  cd "$w6"
  git tag -a v0.5.0 -m "v0.5.0"
  git push origin v0.5.0 >/dev/null 2>&1
)
add_commit_and_push "$w6" notes.txt "feat: ready for release"

run_capture out rc env -C "$w6" ./scripts/release.sh minor --pretend --skip-checks
assert_rc "pretend exits 0" 0 "$rc" "$out"
assert_contains "pretend shows git tag command" 'git tag -a "v0.6.0" -m "v0.6.0"' "$out"
assert_contains "pretend shows git push command" 'git push "origin" "v0.6.0"' "$out"
if git -C "$w6" rev-parse -q --verify refs/tags/v0.6.0 >/dev/null 2>&1; then
  fail "pretend does not create local tag" "v0.6.0 exists locally"
else
  pass "pretend does not create local tag"
fi
if git --git-dir="$r6" rev-parse -q --verify refs/tags/v0.6.0 >/dev/null 2>&1; then
  fail "pretend does not push remote tag" "v0.6.0 exists on remote"
else
  pass "pretend does not push remote tag"
fi

# --- 7. Interactive confirmation: empty Enter, 'n', and 'y' ---
out="$(printf '\n' | env -C "$w6" ./scripts/release.sh minor --skip-checks 2>&1)" && rc=0 || rc=$?
if [[ "$rc" -ne 0 ]]; then
  assert_contains "empty Enter aborts" "Aborted; no tag was created." "$out"
else
  fail "empty Enter aborts" "expected non-zero exit"
fi

out="$(printf 'n\n' | env -C "$w6" ./scripts/release.sh minor --skip-checks 2>&1)" && rc=0 || rc=$?
if [[ "$rc" -ne 0 ]]; then
  assert_contains "'n' aborts" "Aborted; no tag was created." "$out"
else
  fail "'n' aborts" "expected non-zero exit"
fi

if git -C "$w6" rev-parse -q --verify refs/tags/v0.6.0 >/dev/null 2>&1; then
  fail "aborted confirmations create no tag" "v0.6.0 exists locally"
else
  pass "aborted confirmations create no tag"
fi

out="$(printf 'y\n' | env -C "$w6" ./scripts/release.sh minor --skip-checks 2>&1)" && rc=0 || rc=$?
assert_rc "'y' confirmation exits 0" 0 "$rc" "$out"
assert_eq "created tag is annotated" "tag" "$(git -C "$w6" cat-file -t v0.6.0)"
assert_eq "annotated tag message matches tag" "v0.6.0" "$(git -C "$w6" tag -l --format='%(contents)' v0.6.0)"
if git --git-dir="$r6" rev-parse -q --verify refs/tags/v0.6.0 >/dev/null 2>&1; then
  pass "tag pushed to bare remote"
else
  fail "tag pushed to bare remote" "v0.6.0 missing from bare remote"
fi

# --- 8. NO_PUSH=1 creates local tag only ---
add_commit_and_push "$w6" notes.txt "fix: local only tag"
out="$(printf 'y\n' | env -C "$w6" ./scripts/release.sh patch --no-push --skip-checks 2>&1)" && rc=0 || rc=$?
assert_rc "no-push exits 0" 0 "$rc" "$out"
assert_eq "no-push creates annotated local tag" "tag" "$(git -C "$w6" cat-file -t v0.6.1)"
if git --git-dir="$r6" rev-parse -q --verify refs/tags/v0.6.1 >/dev/null 2>&1; then
  fail "no-push does not push remote tag" "v0.6.1 unexpectedly on remote"
else
  pass "no-push does not push remote tag"
fi

# --- 9. Go quality checks (real go test -race + cross-OS go vet) ---
IFS='|' read -r r9 w9 <<< "$(setup_fixture go_checks)"
(
  cd "$w9"
  git tag -a v0.1.0 -m "v0.1.0"
  git push origin v0.1.0 >/dev/null 2>&1
  cat > main_test.go <<'EOF'
package main

import "testing"

func TestAdd(t *testing.T) {
	if got := Add(2, 3); got != 999 {
		t.Fatalf("Add(2, 3) = %d, want 999", got)
	}
}
EOF
  git add main_test.go
  git commit -m "test: intentionally break test" >/dev/null
  git push origin main >/dev/null 2>&1
)
run_capture out rc env -C "$w9" ./scripts/release.sh patch --pretend
if [[ "$rc" -ne 0 ]]; then
  assert_contains "failing Go test aborts release" "FAIL" "$out"
else
  fail "failing Go test aborts release" "expected non-zero exit"
fi

(
  cd "$w9"
  cat > main_test.go <<'EOF'
package main

import "testing"

func TestAdd(t *testing.T) {
	if got := Add(2, 3); got != 5 {
		t.Fatalf("Add(2, 3) = %d, want 5", got)
	}
}
EOF
  git add main_test.go
  git commit -m "test: fix test" >/dev/null
  git push origin main >/dev/null 2>&1
)
out="$(printf 'y\n' | env -C "$w9" ./scripts/release.sh patch 2>&1)" && rc=0 || rc=$?
assert_rc "passing Go checks allow release" 0 "$rc" "$out"
if git --git-dir="$r9" rev-parse -q --verify refs/tags/v0.1.1 >/dev/null 2>&1; then
  pass "Go-verified release pushed v0.1.1"
else
  fail "Go-verified release pushed v0.1.1" "v0.1.1 missing from remote"
fi

# --- 10. Makefile integration ---
IFS='|' read -r r10 w10 <<< "$(setup_fixture makefile_integration)"
(
  cd "$w10"
  git tag -a v0.5.0 -m "v0.5.0"
  git push origin v0.5.0 >/dev/null 2>&1
)
add_commit_and_push "$w10" notes.txt "feat: makefile test"

run_capture out rc env -C "$w10" make help
assert_rc "make help exits 0" 0 "$rc" "$out"
assert_contains "make help lists release-patch" "release-patch" "$out"
assert_contains "make help lists release-minor" "release-minor" "$out"
assert_contains "make help lists release-major" "release-major" "$out"
assert_contains "make help lists PRETEND=1" "PRETEND=1" "$out"
assert_contains "make help lists NO_PUSH=1" "NO_PUSH=1" "$out"
assert_contains "make help lists SKIP_CHECKS=1" "SKIP_CHECKS=1" "$out"

run_capture out rc env -C "$w10" make release
if [[ "$rc" -ne 0 ]]; then
  assert_contains "make release without VERSION fails with message" "No release bump mode or VERSION specified." "$out"
  assert_contains "make release without VERSION shows candidates" "minor=v0.6.0" "$out"
  assert_not_contains "make release does not pass git describe VERSION" "Invalid SemVer tag" "$out"
else
  fail "make release without VERSION fails" "expected non-zero exit, got 0; output: $out"
fi

run_capture out rc env -C "$w10" make release VERSION=v0.6.0 PRETEND=1 SKIP_CHECKS=1
assert_rc "make release VERSION=v0.6.0 PRETEND=1 exits 0" 0 "$rc" "$out"
assert_contains "make release pretend shows [PRETEND]" "[PRETEND]" "$out"
assert_contains "make release pretend shows v0.6.0" "v0.5.0 -> v0.6.0" "$out"

out="$(printf 'y\n' | env -C "$w10" make release-minor SKIP_CHECKS=1 2>&1)" && rc=0 || rc=$?
assert_rc "make release-minor exits 0" 0 "$rc" "$out"
if git --git-dir="$r10" rev-parse -q --verify refs/tags/v0.6.0 >/dev/null 2>&1; then
  pass "make release-minor pushed v0.6.0"
else
  fail "make release-minor pushed v0.6.0" "v0.6.0 missing from remote"
fi

printf '\nSummary: %d passed, %d failed\n' "$PASS" "$FAIL"
if [[ "$FAIL" -ne 0 ]]; then
  exit 1
fi
