#!/usr/bin/env bash
# Check that a company's public job board works before adding it to configs/companies.yaml.
# Usage: scripts/probe-board.sh <greenhouse|lever|ashby> <board-token>
set -euo pipefail

ats="${1:-}"; token="${2:-}"
if [[ -z "$ats" || -z "$token" ]]; then
  echo "usage: make probe ats=<greenhouse|lever|ashby> token=<board-token>" >&2
  exit 1
fi

case "$ats" in
  greenhouse) url="https://boards-api.greenhouse.io/v1/boards/${token}/jobs"
              count='.jobs | length'; titles='.jobs[:5][] | "  - \(.title)  [\(.location.name)]"' ;;
  lever)      url="https://api.lever.co/v0/postings/${token}?mode=json"
              count='length'; titles='.[:5][] | "  - \(.text)  [\(.categories.location)]"' ;;
  ashby)      url="https://api.ashbyhq.com/posting-api/job-board/${token}"
              count='.jobs | length'; titles='.jobs[:5][] | "  - \(.title)  [\(.location)]"' ;;
  *) echo "unknown ats '$ats' (use greenhouse, lever or ashby)" >&2; exit 1 ;;
esac

body="$(curl -fsS -m 20 -A "job-radar-probe" "$url")" || { echo "FAIL: $url" >&2; exit 1; }
if ! n="$(jq -er "$count" <<<"$body" 2>/dev/null)"; then
  echo "FAIL: unexpected response from $url" >&2; exit 1
fi

echo "$ats/$token: $n open jobs  ($url)"
jq -r "$titles" <<<"$body" 2>/dev/null || true
echo
echo "Add to configs/companies.yaml:"
echo "  - { name: <Company>, ats: $ats, token: $token }"
