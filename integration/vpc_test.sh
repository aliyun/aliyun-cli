#!/usr/bin/env bash
set -euo pipefail
: "${ALIBABA_CLOUD_SECURITY_TOKEN:?temporary credentials required}"
: "${REGION_ID:?VPC region required}"
: "${CLI_CI_SESSION:?unique run name required}"

vpc_id=
cleanup() {
    local status=$?
    trap - EXIT
    if [[ -n "$vpc_id" ]]; then
        # The VPC may still be Pending immediately after creation.
        for delay in 0 2 5 10 20 30; do
            sleep "$delay"
            if aliyun vpc DeleteVpc --VpcId "$vpc_id" --region "$REGION_ID" \
                --secure >/dev/null 2>&1; then
                exit "$status"
            fi
        done
        echo "Could not remove $vpc_id in $REGION_ID" >&2
        exit 1
    fi
    exit "$status"
}
trap cleanup EXIT
trap 'exit 1' INT TERM

vpc_id=$(aliyun vpc CreateVpc --VpcName "$CLI_CI_SESSION" --ClientToken "$CLI_CI_SESSION" \
    --Tag.1.Key cli-ci --Tag.1.Value github-aliyun-cli \
    --region "$REGION_ID" --secure |
    jq -er '.VpcId | strings | select(test("^vpc-[a-zA-Z0-9]+$"))')
echo "Created $vpc_id in $REGION_ID for $CLI_CI_SESSION"
