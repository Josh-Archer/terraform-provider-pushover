#!/usr/bin/env bash
# Decide whether a release run for a tag still has work to do. Used by
# .github/workflows/release.yml before the signing key is imported.
#
#   scripts/check-release-state.sh <vSemVer> [release.json]
#
# release.json is a `gh api repos/<repo>/releases/tags/<tag>` payload. Leave
# it out when the tag has no GitHub release yet.
#
# Prints exactly one line on stdout:
#   published=true   the release is published with every expected asset,
#                    including the detached signature. Nothing to do.
#   published=false  there is no release, or one with no assets. Build it.
#
# A release that has some assets but is a draft or is incomplete is refused
# (exit 1). A published release is never overwritten, so GoReleaser does not
# replace existing assets and a rebuild on top of them would fail part-way.
# Delete the leftover assets (or the release, keeping the tag) and run again.
#
# Exit 2: bad arguments or an unreadable payload.
set -euo pipefail

if [[ $# -lt 1 || $# -gt 2 ]]; then
  echo "usage: check-release-state.sh <vSemVer> [release.json]" >&2
  exit 2
fi

release_tag="$1"
release_json="${2:-}"

semver_pattern='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$'
if [[ ! "${release_tag}" =~ ${semver_pattern} ]]; then
  echo "release tag must be exact v-prefixed SemVer, got '${release_tag}'" >&2
  exit 2
fi

if [[ -z "${release_json}" ]]; then
  echo "published=false"
  exit 0
fi
if [[ ! -f "${release_json}" ]]; then
  echo "release payload '${release_json}' does not exist" >&2
  exit 2
fi
if ! jq -e 'type == "object" and (.assets | type == "array") and (.draft | type == "boolean")' \
  >/dev/null 2>&1 <"${release_json}"; then
  echo "release payload '${release_json}' is not a GitHub release object" >&2
  exit 2
fi

# The assets .goreleaser.yml produces: one zip per build target, the registry
# manifest, the checksum file and its detached signature. Keep the target list
# in step with the goos/goarch matrix there.
prefix="terraform-provider-pushover_${release_tag#v}"
targets=(
  darwin_amd64 darwin_arm64
  freebsd_amd64
  linux_386 linux_amd64 linux_arm linux_arm64
  windows_386 windows_amd64
)
expected=(
  "${prefix}_SHA256SUMS"
  "${prefix}_SHA256SUMS.sig"
  "${prefix}_manifest.json"
)
for target in "${targets[@]}"; do
  expected+=("${prefix}_${target}.zip")
done

asset_count="$(jq -r '.assets | length' <"${release_json}")"
if [[ "${asset_count}" == 0 ]]; then
  echo "published=false"
  exit 0
fi

# Only fully uploaded assets count. A payload without a state field (a hand
# written fixture) is taken as uploaded.
uploaded="$(jq -r '.assets[] | select((.state // "uploaded") == "uploaded") | .name' <"${release_json}")"
missing=()
for name in "${expected[@]}"; do
  if ! grep -Fxq -- "${name}" <<<"${uploaded}"; then
    missing+=("${name}")
  fi
done

draft="$(jq -r '.draft' <"${release_json}")"
if [[ "${draft}" == "false" && ${#missing[@]} -eq 0 ]]; then
  echo "published=true"
  exit 0
fi

{
  if [[ "${draft}" == "true" ]]; then
    echo "Release ${release_tag} is a draft that already has ${asset_count} asset(s)."
  else
    echo "Release ${release_tag} is published but incomplete: ${#missing[@]} expected asset(s) missing."
    printf '  missing: %s\n' "${missing[@]}"
  fi
  echo "Existing release assets are never overwritten. Delete the leftover assets"
  echo "(or the release, keeping the tag) and run the release again."
} >&2
exit 1
