#!/usr/bin/env bash
# Fail when a workflow uses an action by tag or branch instead of a full
# commit SHA (issue #56). A moved tag would run new code in these workflows
# without a diff in this repository.
#
# Usage: scripts/check-action-pins.sh [workflow-dir]
set -euo pipefail

dir="${1:-.github/workflows}"
status=0
found=0

shopt -s nullglob
files=("${dir}"/*.yml "${dir}"/*.yaml)
if [[ ${#files[@]} -eq 0 ]]; then
  echo "No workflow files found in ${dir}." >&2
  exit 1
fi

for file in "${files[@]}"; do
  lineno=0
  while IFS= read -r line || [[ -n "${line}" ]]; do
    lineno=$((lineno + 1))
    [[ "${line}" =~ ^[[:space:]]*(-[[:space:]]+)?uses:[[:space:]]*(.*)$ ]] || continue
    ref="${BASH_REMATCH[2]}"
    ref="${ref%%#*}"
    ref="${ref%"${ref##*[![:space:]]}"}"
    ref="${ref#[\"\']}"
    ref="${ref%[\"\']}"
    found=$((found + 1))
    case "${ref}" in
      ./*) continue ;; # Local action, versioned with this repository.
      docker://*@sha256:*) continue ;;
    esac
    if [[ ! "${ref}" =~ ^[A-Za-z0-9._-]+/[A-Za-z0-9._/-]+@[0-9a-f]{40}$ ]]; then
      echo "${file}:${lineno}: '${ref}' is not pinned to a 40-character commit SHA." >&2
      status=1
    fi
  done <"${file}"
done

if [[ ${found} -eq 0 ]]; then
  echo "No 'uses:' lines found in ${dir}; the check would pass vacuously." >&2
  exit 1
fi

if [[ ${status} -eq 0 ]]; then
  echo "All ${found} action references in ${dir} are pinned to commit SHAs."
fi
exit "${status}"
