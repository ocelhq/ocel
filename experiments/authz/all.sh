#!/usr/bin/env bash
# ./all.sh [language...]    checks every tool in every language, one line each
cd "$(dirname "$0")"
for language in "${@:-typescript python go rust}"; do
  for language in $language; do
    case $language in
      typescript) files=typescript/tools/*.ts ;;
      python) files=python/tools/*.py ;;
      go) files=go/tools/*/*.go ;;
      rust) files=rust/src/tools/*.rs ;;
    esac
    for file in $files; do
      case $language in
        go) tool=$(basename "$(dirname "$file")") ;;
        *) tool=$(basename "${file%.*}") ;;
      esac
      [ "$tool" = mod ] && continue
      printf '%-11s %-9s %s\n' "$language" "$tool" "$(./run.sh "$language" "$tool" 2>&1 | tail -1)"
    done
  done
done
