#!/usr/bin/env bash
set -euo pipefail
: "${ALIBABA_CLOUD_SECURITY_TOKEN:?temporary credentials required}"
: "${CLI_CI_OSS_BUCKET:?test bucket required}"
: "${CLI_CI_SESSION:?unique run name required}"
[[ "$CLI_CI_OSS_BUCKET" =~ ^[a-z0-9][a-z0-9-]+[a-z0-9]$ ]] || exit 1
[[ "$CLI_CI_SESSION" =~ ^[a-zA-Z0-9.-]+$ ]] || exit 1

work=$(mktemp -d)
prefix="oss://$CLI_CI_OSS_BUCKET/cli-ci/$CLI_CI_SESSION/"
object="${prefix}test.txt"
oss() {
    aliyun oss "$@" --region cn-hangzhou --sign-version v4
}
cleanup() {
    local status=$?
    trap - EXIT
    if ! oss rm "$object" -f; then
        echo "Could not remove $object" >&2
        status=1
    fi
    rm -f "$work/test.txt" "$work/downloaded.txt" "$work/list.txt"
    rmdir "$work"
    exit "$status"
}
trap cleanup EXIT
trap 'exit 1' INT TERM

printf 'version1\n' > "$work/test.txt"
oss cp "$work/test.txt" "$object" -f
first=$(oss cat "$object")
[[ "$first" == version1 ]] || exit 1
oss ls "$prefix" > "$work/list.txt"
grep -F 'test.txt' "$work/list.txt" >/dev/null
printf 'version2\n' > "$work/test.txt"
oss cp "$work/test.txt" "$object" -f
oss cp "$object" "$work/downloaded.txt" -f
cmp "$work/test.txt" "$work/downloaded.txt"
