#!/usr/bin/env bash
set -euo pipefail

docs=true
site=false
windows=false
package=false
while IFS= read -r -d '' path; do
  case "$path" in
    .changes/v*.md|.github/*|scripts/ci-*|mise.toml|go.mod|go.sum|package.json|pnpm-*)
      windows=true
      package=true
      ;;
    packages/cli/*|.goreleaser.yaml|www/public/install.sh|cli/cmd/*|pkg/version/*|LICENSE)
      package=true
      ;;
    cli/internal/build/*|cli/internal/process/*|cli/internal/dotocel/*|cli/internal/framework/*|\
    pkg/buildoutput/*|pkg/runtime/node/*|packages/nextjs-*|packages/node-tracer/*|\
    platform/aws/compute/node/*|tests/apps/nextjs*|*_windows.go|*_windows_test.go)
      windows=true
      ;;
    www/content/docs/*.mdx|www/content/docs/meta.json)
      site=true
      continue
      ;;
    *.md)
      continue
      ;;
  esac
  docs=false
done

if [[ $docs == false && $1 == push ]]; then
  windows=true
  package=true
fi

echo "docs=$docs"
echo "site=$site"
echo "full_windows=$windows"
echo "package=$package"
