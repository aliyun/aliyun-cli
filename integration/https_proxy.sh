#!/usr/bin/env bash
set -euo pipefail
: "${ALIBABA_CLOUD_SECURITY_TOKEN:?temporary credentials required}"
: "${REGION_ID:?STS region required}"

# Fail locally instead of sending a request to an external proxy.
unset NO_PROXY no_proxy https_proxy
export HTTPS_PROXY=http://127.0.0.1:1
if result=$(aliyun sts GetCallerIdentity --secure --region "$REGION_ID" 2>&1); then
    echo "Expected the unreachable HTTPS proxy to prevent the STS request" >&2
    exit 1
fi
[[ "$result" == *"127.0.0.1:1"* && "$result" == *"connect"* ]]
