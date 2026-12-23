#!/usr/bin/env bash
# Waits until the job "Translate" of this run has uploaded the translated tests, and unpacks them to ./tests.
# The jobs that need them don't wait before they start, because they take as long to get ready themselves.
set -euo pipefail
run=repos/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID
tries=0
until [ "$(gh api "$run/artifacts?name=tests" --jq .total_count)" != 0 ]; do
  sleep 4
  tries=$((tries + 1))
  # Not every time, because GitHub limits the number of requests.
  if [ $((tries % 5)) = 0 ] && gh api "$run/jobs" --jq '.jobs[] | select(.name == "Translate").conclusion' | grep -E 'failure|cancelled|timed_out'; then
    echo "There are no tests: see the job Translate" >&2
    exit 1
  fi
done
# GitHub lists it a moment before it can be downloaded (HTTP 404).
for wait in 2 5 10 fail; do
  if gh run download "$GITHUB_RUN_ID" -R "$GITHUB_REPOSITORY" -n tests -D tests; then break; fi
  [ $wait != fail ] || exit 1
  sleep $wait
done
tar -xzf tests/tests.tar.gz -C tests
