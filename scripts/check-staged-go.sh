#!/bin/sh
set -eu

# Read index contents so unstaged edits never affect the result or get staged.
git diff --cached --name-only --diff-filter=ACMR -z -- 'cli/*.go' |
  xargs -0 sh -c '
    set -eu
    staged=$(mktemp)
    trap "rm -f -- \"$staged\"" EXIT
    for file do
      git show ":$file" > "$staged"
      unformatted=$(gofmt -l "$staged")
      if [ -n "$unformatted" ]; then
        printf "Go formatting required: %s\nRun mise run format:go, then stage the formatted files.\n" "$file" >&2
        exit 1
      fi
    done
  ' sh
