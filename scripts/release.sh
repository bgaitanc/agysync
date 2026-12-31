#!/usr/bin/env bash
set -euo pipefail

# Defaults
REMOTE="origin"
RELEASE_BRANCH="main"
PRETEND=0
NO_PUSH=0
SKIP_CHECKS=0
MODE=""
EXPLICIT_VERSION=""

# SemVer regex: strict vMAJOR.MINOR.PATCH with optional pre-release suffix.
SEMVER_RE='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$'
STABLE_SEMVER_RE='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'

# Portage-style 16-color ANSI formatting, evaluated independently for stdout/stderr.
use_color_stdout=0
use_color_stderr=0
if [[ -t 1 && -z "${NO_COLOR+x}" && "${TERM:-}" != "dumb" ]]; then
  use_color_stdout=1
fi
if [[ -t 2 && -z "${NO_COLOR+x}" && "${TERM:-}" != "dumb" ]]; then
  use_color_stderr=1
fi

set_palette() {
  local enabled="$1"
  if [[ "$enabled" -eq 1 ]]; then
    C_GREEN=$'\033[1;32m'
    C_CYAN=$'\033[1;36m'
    C_YELLOW=$'\033[1;33m'
    C_RED=$'\033[1;31m'
    C_BLUE=$'\033[1;34m'
    C_MAGENTA=$'\033[1;35m'
    C_DIM=$'\033[2m'
    C_RESET=$'\033[0m'
  else
    C_GREEN=""
    C_CYAN=""
    C_YELLOW=""
    C_RED=""
    C_BLUE=""
    C_MAGENTA=""
    C_DIM=""
    C_RESET=""
  fi
}

log_info() {
  set_palette "$use_color_stdout"
  printf '%s*%s %s\n' "$C_GREEN" "$C_RESET" "$*"
}

log_warn() {
  set_palette "$use_color_stderr"
  printf '%s*%s %s\n' "$C_YELLOW" "$C_RESET" "$*" >&2
}

log_err() {
  set_palette "$use_color_stderr"
  printf '%s!%s %s\n' "$C_RED" "$C_RESET" "$*" >&2
}

log_section() {
  set_palette "$use_color_stdout"
  printf '\n%s%s%s\n' "$C_YELLOW" "$*" "$C_RESET"
}

latest_stable_tag() {
  local tag
  while IFS= read -r tag; do
    if [[ "$tag" =~ $STABLE_SEMVER_RE ]]; then
      printf '%s\n' "$tag"
      return 0
    fi
  done < <(git tag -l 'v[0-9]*.[0-9]*.[0-9]*' --sort=-v:refname)
  return 0
}

bump_version() {
  local base="$1"
  local kind="$2"
  local raw="${base#v}"
  local major minor patch

  if [[ -z "$raw" ]]; then
    raw="0.0.0"
  fi
  IFS=. read -r major minor patch <<< "$raw"

  case "$kind" in
    patch) printf 'v%d.%d.%d\n' "$major" "$minor" "$((patch + 1))" ;;
    minor) printf 'v%d.%d.0\n' "$major" "$((minor + 1))" ;;
    major) printf 'v%d.0.0\n' "$((major + 1))" ;;
    *)
      log_err "Internal error: unknown bump kind '$kind'."
      exit 1
      ;;
  esac
}

validate_semver() {
  local ver="$1"
  if [[ ! "$ver" =~ $SEMVER_RE ]]; then
    return 1
  fi
  return 0
}

print_usage() {
  local fd="$1"
  local palette_flag="$use_color_stdout"
  if [[ "$fd" -eq 2 ]]; then
    palette_flag="$use_color_stderr"
  fi
  set_palette "$palette_flag"

  local usage_text=""
  if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    local last
    last="$(latest_stable_tag)"
    local display_last="${last:-(none)}"
    local next_patch next_minor next_major
    next_patch="$(bump_version "$last" patch)"
    next_minor="$(bump_version "$last" minor)"
    next_major="$(bump_version "$last" major)"
    usage_text+="${C_YELLOW}Current stable tag:${C_RESET} ${C_CYAN}${display_last}${C_RESET}\n"
    usage_text+="${C_YELLOW}Next candidates:${C_RESET}    patch=${C_GREEN}${next_patch}${C_RESET}  minor=${C_GREEN}${next_minor}${C_RESET}  major=${C_GREEN}${next_major}${C_RESET}\n\n"
  fi

  usage_text+="${C_YELLOW}Usage:${C_RESET}\n"
  usage_text+="  make release-patch                  Bump patch version, tag & push\n"
  usage_text+="  make release-minor                  Bump minor version, tag & push\n"
  usage_text+="  make release-major                  Bump major version, tag & push\n"
  usage_text+="  make release VERSION=vX.Y.Z         Create & push an explicit SemVer tag\n\n"
  usage_text+="${C_YELLOW}Direct script usage:${C_RESET}\n"
  usage_text+="  scripts/release.sh <patch|minor|major|--version vX.Y.Z> [options]\n\n"
  usage_text+="${C_YELLOW}Options:${C_RESET}\n"
  usage_text+="  --pretend         Run checks and show summary/commands without tagging or pushing\n"
  usage_text+="  --no-push         Create the annotated local tag only (skip git push)\n"
  usage_text+="  --skip-checks     Skip local go test and multi-OS go vet checks\n"
  usage_text+="  --remote <name>   Target git remote (default: origin)\n"
  usage_text+="  --branch <name>   Allowed release branch (default: main)\n"
  usage_text+="  -h, --help        Show this help message\n"

  if [[ "$fd" -eq 2 ]]; then
    printf '%b' "$usage_text" >&2
  else
    printf '%b' "$usage_text"
  fi
}

# Parse CLI arguments
while [[ $# -gt 0 ]]; do
  case "$1" in
    patch|minor|major)
      if [[ -n "$MODE" || -n "$EXPLICIT_VERSION" ]]; then
        log_err "Conflicting version selection: cannot combine '$1' with an existing mode or --version."
        exit 1
      fi
      MODE="$1"
      shift
      ;;
    --version)
      if [[ $# -lt 2 ]]; then
        log_err "Option --version requires a value (e.g., --version v1.2.3)."
        exit 1
      fi
      if [[ -n "$MODE" || -n "$EXPLICIT_VERSION" ]]; then
        log_err "Conflicting version selection: cannot combine '--version' with an existing mode or --version."
        exit 1
      fi
      if [[ -z "$2" ]]; then
        log_err "Option --version requires a non-empty SemVer tag (e.g., v1.2.3)."
        exit 1
      fi
      EXPLICIT_VERSION="$2"
      shift 2
      ;;
    --version=*)
      val="${1#--version=}"
      if [[ -n "$MODE" || -n "$EXPLICIT_VERSION" ]]; then
        log_err "Conflicting version selection: cannot combine '--version' with an existing mode or --version."
        exit 1
      fi
      if [[ -z "$val" ]]; then
        log_err "Option --version requires a non-empty SemVer tag (e.g., v1.2.3)."
        exit 1
      fi
      EXPLICIT_VERSION="$val"
      shift
      ;;
    --pretend)
      PRETEND=1
      shift
      ;;
    --no-push)
      NO_PUSH=1
      shift
      ;;
    --skip-checks)
      SKIP_CHECKS=1
      shift
      ;;
    --remote)
      if [[ $# -lt 2 || -z "$2" ]]; then
        log_err "Option --remote requires a non-empty remote name."
        exit 1
      fi
      REMOTE="$2"
      shift 2
      ;;
    --remote=*)
      val="${1#--remote=}"
      if [[ -z "$val" ]]; then
        log_err "Option --remote requires a non-empty remote name."
        exit 1
      fi
      REMOTE="$val"
      shift
      ;;
    --branch)
      if [[ $# -lt 2 || -z "$2" ]]; then
        log_err "Option --branch requires a non-empty branch name."
        exit 1
      fi
      RELEASE_BRANCH="$2"
      shift 2
      ;;
    --branch=*)
      val="${1#--branch=}"
      if [[ -z "$val" ]]; then
        log_err "Option --branch requires a non-empty branch name."
        exit 1
      fi
      RELEASE_BRANCH="$val"
      shift
      ;;
    -h|--help)
      print_usage 1
      exit 0
      ;;
    *)
      log_err "Unknown argument: '$1'."
      print_usage 2
      exit 1
      ;;
  esac
done

if [[ -z "$MODE" && -z "$EXPLICIT_VERSION" ]]; then
  log_err "No release bump mode or VERSION specified."
  printf '\n' >&2
  print_usage 2
  exit 1
fi

# Validate explicit version syntax early.
if [[ -n "$EXPLICIT_VERSION" ]] && ! validate_semver "$EXPLICIT_VERSION"; then
  log_err "Invalid SemVer tag '${EXPLICIT_VERSION}'."
  log_err "Expected format: vMAJOR.MINOR.PATCH (optional -prerelease), e.g., v0.6.0 or v0.6.0-rc.1 (no leading zeros)."
  exit 1
fi

# --- Preflight Git checks ---
if ! git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  log_err "Not inside a Git repository."
  exit 1
fi

REPO_ROOT="$(git rev-parse --show-toplevel)"
cd "$REPO_ROOT"

if ! git remote get-url "$REMOTE" >/dev/null 2>&1; then
  log_err "Git remote '${REMOTE}' does not exist."
  exit 1
fi

dirty_status="$(git status --porcelain)"
if [[ -n "$dirty_status" ]]; then
  log_err "Working tree is not clean. Commit, stash, or remove local changes before releasing:"
  printf '%s\n' "$dirty_status" >&2
  exit 1
fi

current_branch="$(git symbolic-ref --quiet --short HEAD || true)"
if [[ -z "$current_branch" ]]; then
  log_err "HEAD is detached. Switch to branch '${RELEASE_BRANCH}' before releasing."
  exit 1
fi
if [[ "$current_branch" != "$RELEASE_BRANCH" ]]; then
  log_err "Releases must be created from branch '${RELEASE_BRANCH}' (currently on '${current_branch}')."
  exit 1
fi

log_info "Fetching tags and '${RELEASE_BRANCH}' from '${REMOTE}'..."
git fetch --tags "$REMOTE" "$RELEASE_BRANCH"

if ! git rev-parse -q --verify "refs/remotes/${REMOTE}/${RELEASE_BRANCH}" >/dev/null; then
  log_err "Remote branch '${REMOTE}/${RELEASE_BRANCH}' was not found after fetch."
  exit 1
fi

local_sha="$(git rev-parse HEAD)"
remote_sha="$(git rev-parse "refs/remotes/${REMOTE}/${RELEASE_BRANCH}")"
if [[ "$local_sha" != "$remote_sha" ]]; then
  read -r behind ahead < <(git rev-list --left-right --count "${remote_sha}...${local_sha}")
  if [[ "$behind" -gt 0 && "$ahead" -gt 0 ]]; then
    log_err "Local '${RELEASE_BRANCH}' has diverged from '${REMOTE}/${RELEASE_BRANCH}' (${ahead} ahead, ${behind} behind). Reconcile before releasing."
  elif [[ "$ahead" -gt 0 ]]; then
    log_err "Local '${RELEASE_BRANCH}' is ${ahead} commit(s) ahead of '${REMOTE}/${RELEASE_BRANCH}'. Push first: git push ${REMOTE} ${RELEASE_BRANCH}"
  else
    log_err "Local '${RELEASE_BRANCH}' is ${behind} commit(s) behind '${REMOTE}/${RELEASE_BRANCH}'. Pull first: git pull --ff-only ${REMOTE} ${RELEASE_BRANCH}"
  fi
  exit 1
fi

# Resolve version after fetch so remote-only tags are respected.
LAST_TAG="$(latest_stable_tag)"
if [[ -n "$EXPLICIT_VERSION" ]]; then
  NEXT_TAG="$EXPLICIT_VERSION"
else
  NEXT_TAG="$(bump_version "$LAST_TAG" "$MODE")"
fi

if git rev-parse -q --verify "refs/tags/${NEXT_TAG}" >/dev/null; then
  log_err "Tag '${NEXT_TAG}' already exists locally."
  exit 1
fi

remote_tag_ref="$(git ls-remote --tags "$REMOTE" "refs/tags/${NEXT_TAG}")"
if [[ -n "$remote_tag_ref" ]]; then
  log_err "Tag '${NEXT_TAG}' already exists on remote '${REMOTE}'."
  exit 1
fi

if [[ -n "$LAST_TAG" ]]; then
  commit_count="$(git rev-list --count "${LAST_TAG}..HEAD")"
  if [[ "$commit_count" -eq 0 ]]; then
    log_err "No new commits since '${LAST_TAG}'. Nothing to release."
    exit 1
  fi
  commit_log="$(git log --no-decorate --oneline "${LAST_TAG}..HEAD")"
else
  commit_count="$(git rev-list --count HEAD)"
  if [[ "$commit_count" -eq 0 ]]; then
    log_err "Repository has no commits to tag."
    exit 1
  fi
  commit_log="$(git log --no-decorate --oneline HEAD)"
fi

# --- Local Go quality checks ---
if [[ "$SKIP_CHECKS" -eq 1 ]]; then
  log_warn "Skipping local Go test and vet checks (SKIP_CHECKS=1 / --skip-checks)."
else
  log_section "Running local quality checks..."

  log_info "go test -race ./..."
  go test -race ./...

  log_info "go vet ./..."
  go vet ./...

  log_info "CGO_ENABLED=0 GOOS=windows go vet ./..."
  CGO_ENABLED=0 GOOS=windows go vet ./...

  log_info "CGO_ENABLED=0 GOOS=darwin go vet ./..."
  CGO_ENABLED=0 GOOS=darwin go vet ./...

  log_info "CGO_ENABLED=0 GOOS=freebsd go vet ./..."
  CGO_ENABLED=0 GOOS=freebsd go vet ./...
fi

# --- Release summary ---
head_summary="$(git log -1 --no-decorate --format='%h %s' HEAD)"
last_display="${LAST_TAG:-(none)}"

set_palette "$use_color_stdout"
log_section "Release summary"
printf '  %sRemote:%s  %s\n' "$C_CYAN" "$C_RESET" "$REMOTE"
printf '  %sBranch:%s  %s\n' "$C_CYAN" "$C_RESET" "$RELEASE_BRANCH"
printf '  %sHEAD:%s    %s\n' "$C_CYAN" "$C_RESET" "$head_summary"
printf '  %sVersion:%s %s -> %s%s%s\n' "$C_CYAN" "$C_RESET" "$last_display" "$C_GREEN" "$NEXT_TAG" "$C_RESET"
printf '  %sCommits:%s %d\n' "$C_CYAN" "$C_RESET" "$commit_count"
while IFS= read -r line; do
  printf '    %s%s%s\n' "$C_DIM" "$line" "$C_RESET"
done <<< "$commit_log"

printf '\n  %sPlanned commands:%s\n' "$C_CYAN" "$C_RESET"
printf '    git tag -a "%s" -m "%s"\n' "$NEXT_TAG" "$NEXT_TAG"
if [[ "$NO_PUSH" -eq 0 ]]; then
  printf '    git push "%s" "%s"\n' "$REMOTE" "$NEXT_TAG"
else
  printf '    %s(skipping push due to NO_PUSH=1 / --no-push)%s\n' "$C_DIM" "$C_RESET"
fi
printf '\n'

if [[ "$PRETEND" -eq 1 ]]; then
  printf '%s[PRETEND]%s Dry run complete; no tag was created or pushed.\n' "$C_MAGENTA" "$C_RESET"
  exit 0
fi

# --- Interactive confirmation ---
if [[ "$NO_PUSH" -eq 1 ]]; then
  printf 'Proceed with creating local tag %s (NO_PUSH=1)? [y/N] ' "$NEXT_TAG"
else
  printf 'Proceed with creating and pushing %s to %s? [y/N] ' "$NEXT_TAG" "$REMOTE"
fi

IFS= read -r reply || reply=""
case "$reply" in
  y|Y|yes|YES)
    ;;
  *)
    log_warn "Aborted; no tag was created."
    exit 1
    ;;
esac

# --- Execute tag and optional push ---
log_info "Creating annotated tag '${NEXT_TAG}'..."
git tag -a "$NEXT_TAG" -m "$NEXT_TAG"

if [[ "$NO_PUSH" -eq 1 ]]; then
  log_info "Local annotated tag '${NEXT_TAG}' created (not pushed)."
  printf '  To push later:   git push "%s" "%s"\n' "$REMOTE" "$NEXT_TAG"
  printf '  To delete local: git tag -d "%s"\n' "$NEXT_TAG"
  exit 0
fi

log_info "Pushing tag '${NEXT_TAG}' to '${REMOTE}'..."
if ! git push "$REMOTE" "$NEXT_TAG"; then
  log_err "Failed to push tag '${NEXT_TAG}' to '${REMOTE}'."
  log_err "The local annotated tag '${NEXT_TAG}' was already created."
  log_err "To retry push:   git push \"${REMOTE}\" \"${NEXT_TAG}\""
  log_err "To delete local: git tag -d \"${NEXT_TAG}\""
  exit 1
fi

log_info "Released '${NEXT_TAG}' to '${REMOTE}'. GitHub Actions will build binaries and publish the GitHub Release."
