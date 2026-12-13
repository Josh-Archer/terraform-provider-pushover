#!/usr/bin/env bash
# Test for scripts/check-release-state.sh. No network and no secrets: the
# release payloads are fixtures written here.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
checker="${repo_root}/scripts/check-release-state.sh"
version="1.2.3"
prefix="terraform-provider-pushover_${version}"

test_root="$(mktemp -d)"
trap 'rm -rf "${test_root}"' EXIT

pass() {
  echo "PASS $1"
}

fail() {
  echo "FAIL $1" >&2
  exit 1
}

write_release() {
  # write_release <file> <draft> <asset-list-file> [asset-state]
  local file="$1" draft="$2" assets="$3" state="${4:-uploaded}"
  jq -n --argjson draft "${draft}" --arg state "${state}" --rawfile names "${assets}" \
    '{draft: $draft, assets: ($names | split("\n") | map(select(length > 0)) | map({name: ., state: $state}))}' \
    >"${file}"
}

# expect_refused <name> <stderr-pattern> <checker args...>
expect_refused() {
  local name="$1" pattern="$2" status=0
  shift 2
  bash "${checker}" "$@" >"${test_root}/out" 2>"${test_root}/err" || status=$?
  [[ "${status}" == 1 ]] || fail "${name}: expected exit 1, got ${status}"
  [[ ! -s "${test_root}/out" ]] || fail "${name}: a refusal must not print a published= line"
  grep -q -- "${pattern}" "${test_root}/err" || fail "${name}: stderr does not mention '${pattern}'"
  pass "${name}"
}

# expect_usage_error <name> <checker args...>
expect_usage_error() {
  local name="$1" status=0
  shift
  bash "${checker}" "$@" >/dev/null 2>&1 || status=$?
  [[ "${status}" == 2 ]] || fail "${name}: expected exit 2, got ${status}"
  pass "${name}"
}

complete_assets="${test_root}/complete.txt"
{
  echo "${prefix}_SHA256SUMS"
  echo "${prefix}_SHA256SUMS.sig"
  echo "${prefix}_manifest.json"
  for target in \
    darwin_amd64 darwin_arm64 \
    freebsd_amd64 \
    linux_386 linux_amd64 linux_arm linux_arm64 \
    windows_386 windows_amd64; do
    echo "${prefix}_${target}.zip"
  done
} >"${complete_assets}"

# The fixture must be what .goreleaser.yml really builds: compare the target
# list with the assets of a real release when one is given.
#   RELEASE_ASSET_NAMES=<file with one asset name per line> RELEASE_VERSION=0.0.6
if [[ -n "${RELEASE_ASSET_NAMES:-}" ]]; then
  diff <(sed "s/_${RELEASE_VERSION}_/_${version}_/" "${RELEASE_ASSET_NAMES}" | LC_ALL=C sort) \
    <(LC_ALL=C sort "${complete_assets}") \
    || fail "expected asset list differs from release ${RELEASE_VERSION}"
  pass "expected asset list matches release ${RELEASE_VERSION}"
fi

complete="${test_root}/complete.json"
write_release "${complete}" false "${complete_assets}"
[[ "$(bash "${checker}" "v${version}" "${complete}")" == "published=true" ]] \
  || fail "complete published release must skip"
pass "complete published release skips"

# No release yet, or a release GoReleaser created before any upload: build.
[[ "$(bash "${checker}" "v${version}")" == "published=false" ]] \
  || fail "missing release must build"
pass "missing release builds"
: >"${test_root}/none.txt"
empty="${test_root}/empty.json"
write_release "${empty}" false "${test_root}/none.txt"
[[ "$(bash "${checker}" "v${version}" "${empty}")" == "published=false" ]] \
  || fail "release without assets must build"
pass "release without assets builds"
empty_draft="${test_root}/empty-draft.json"
write_release "${empty_draft}" true "${test_root}/none.txt"
[[ "$(bash "${checker}" "v${version}" "${empty_draft}")" == "published=false" ]] \
  || fail "draft without assets must build"
pass "draft without assets builds"

# Anything in between is refused rather than overwritten.
unsigned="${test_root}/unsigned.json"
grep -v '\.sig$' "${complete_assets}" >"${test_root}/unsigned.txt"
write_release "${unsigned}" false "${test_root}/unsigned.txt"
expect_refused "unsigned release is refused" "SHA256SUMS.sig" "v${version}" "${unsigned}"

partial="${test_root}/partial.json"
grep -v 'linux_arm64' "${complete_assets}" >"${test_root}/partial.txt"
write_release "${partial}" false "${test_root}/partial.txt"
expect_refused "release missing a zip is refused" "linux_arm64.zip" "v${version}" "${partial}"

half_uploaded="${test_root}/half-uploaded.json"
write_release "${half_uploaded}" false "${complete_assets}" starter
expect_refused "assets still uploading do not count" "incomplete" "v${version}" "${half_uploaded}"

draft="${test_root}/draft.json"
write_release "${draft}" true "${complete_assets}"
expect_refused "draft with assets is refused" "draft" "v${version}" "${draft}"

# Assets of another version do not complete this one.
expect_refused "assets of another version are refused" "incomplete" "v1.2.4" "${complete}"

# A prerelease tag is checked the same way.
pre_assets="${test_root}/pre.txt"
sed "s/_${version}_/_${version}-rc.1_/" "${complete_assets}" >"${pre_assets}"
pre="${test_root}/pre.json"
write_release "${pre}" false "${pre_assets}"
[[ "$(bash "${checker}" "v${version}-rc.1" "${pre}")" == "published=true" ]] \
  || fail "complete prerelease must skip"
pass "complete prerelease skips"

for bad in 'not-a-tag' 'v1.2' '1.2.3' 'v1.2.3 ' './complete.json'; do
  expect_usage_error "invalid tag '${bad}' is rejected" "${bad}" "${complete}"
done
expect_usage_error "missing payload file is rejected" "v${version}" "${test_root}/absent.json"
echo 'not json' >"${test_root}/garbage.json"
expect_usage_error "unparseable payload is rejected" "v${version}" "${test_root}/garbage.json"
echo '{"message":"Not Found"}' >"${test_root}/notfound.json"
expect_usage_error "an API error object is rejected" "v${version}" "${test_root}/notfound.json"
expect_usage_error "no arguments is rejected"

echo "Release state check skips complete releases, builds missing ones and refuses partial ones."
