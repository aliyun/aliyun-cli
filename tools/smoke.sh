#!/usr/bin/env bash
set -euo pipefail

# On Windows a running child can keep the executable open after the CLI exits.
# Exercise the installed form of the CLI instead of go run's temporary binary.
mkdir -p out/ci-smoke
binary="out/ci-smoke/aliyun$(go env GOEXE)"
go build -o "$binary" ./main

export ALIBABA_CLOUD_CLI_NO_UPDATE_NOTIFIER=1
export ALIBABA_CLOUD_CLI_TELEMETRY_DISABLE=1
export ALIBABA_CLOUD_CLI_TELEMETRY_LOG_DISABLE=1
"$binary"
