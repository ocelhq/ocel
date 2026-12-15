#!/usr/bin/env bash
set -uo pipefail
projects() {
  aws resourcegroupstaggingapi get-resources --tag-filters Key=ocel:project --region "$AWS_REGION" \
    --query 'ResourceTagMappingList[].Tags[?Key==`ocel:project`].Value[]' --output text | tr '\t' '\n' | grep '^hunt-' | sort -u
}
failed=0
for project in $(projects); do
  echo "::group::destroy $project"
  ocel destroy "$project" -p aws --yes --verbose || { echo "::error::destroy $project failed"; failed=1; }
  echo "::endgroup::"
done
left=$(projects)
if [ -n "$left" ]; then
  echo "::error::hunt projects still tagged in the account: $left"
  exit 1
fi
echo "no hunt-* projects left"
exit $failed
