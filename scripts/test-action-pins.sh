#!/usr/bin/env bash
# Test for scripts/check-action-pins.sh. No network: workflows are fixtures
# written here.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
checker="${repo_root}/scripts/check-action-pins.sh"
sha="11d5960a326750d5838078e36cf38b85af677262"

test_root="$(mktemp -d)"
trap 'rm -rf "${test_root}"' EXIT

pass() {
  echo "PASS $1"
}

fail() {
  echo "FAIL $1" >&2
  exit 1
}

expect() {
  # expect <name> <pass|fail> <workflow-body>
  local name="$1" want="$2" body="$3"
  local dir="${test_root}/${name}"
  mkdir -p "${dir}"
  printf '%s\n' "${body}" >"${dir}/wf.yml"
  if "${checker}" "${dir}" >/dev/null 2>"${dir}/err"; then
    [[ "${want}" == pass ]] || fail "${name}: expected failure"
  else
    [[ "${want}" == fail ]] || { cat "${dir}/err" >&2; fail "${name}: expected success"; }
  fi
  pass "${name}"
}

expect sha-pinned pass "    steps:
      - uses: actions/checkout@${sha} # v4
      - name: Go
        uses: actions/setup-go@${sha}
      - uses: \"github/codeql-action/init@${sha}\""

expect local-and-docker pass "    steps:
      - uses: ./.github/actions/local
      - uses: docker://alpine@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

expect tag fail "    steps:
      - uses: actions/checkout@v4"

expect tag-after-name fail "    steps:
      - name: Set up
        uses: opentofu/setup-opentofu@v1"

expect branch fail "    steps:
      - uses: actions/checkout@main"

expect short-sha fail "    steps:
      - uses: actions/checkout@11d5960"

expect sha-in-comment-only fail "    steps:
      - uses: actions/checkout@v4 # ${sha}"

expect reusable-workflow-tag fail "jobs:
  call:
    uses: octo/repo/.github/workflows/ci.yml@v1"

expect no-uses fail "    steps:
      - run: echo hi"

# The repository's own workflows must pass.
"${checker}" "${repo_root}/.github/workflows" >/dev/null || fail "repository workflows"
pass "repository workflows"
