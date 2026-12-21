# GitHub cloud tests

The Go build, unit tests and smoke tests do not use a cloud identity. The
separate cloud workflow runs on Linux and macOS in this repository. It uses
GitHub OIDC to obtain temporary credentials for a dedicated CLI role and checks
the role and session with GetCallerIdentity before creating resources. After
that check passes, the VPC, OSS and proxy steps can each report a result even
if another service fails. A failed step still fails the job.

## Provisioning

Set the following GitHub Actions **repository variables**. The cloud job fails
if any of the four variables is missing.

| Variable | Value |
| --- | --- |
| `CLI_CI_OIDC_PROVIDER_ARN` | RAM provider for GitHub Actions with audience `sts.aliyuncs.com` |
| `CLI_CI_REGION_ID` | VPC test region, independent of the OSS region |
| `CLI_CI_OSS_BUCKET` | Dedicated test bucket in `cn-hangzhou`, without the URI scheme |
| `CLI_CI_ROLE_ARN` | Dedicated CLI test role ARN |

Restrict trust to the GitHub issuer, the audience above and the exact
branch subjects for `master` and `codex/cli-ci-oidc` in `aliyun/aliyun-cli`.
Both push and manual runs are limited to these two branches.
Any branch allowed by RAM can use the role from its workflows. Use a
dedicated test account and isolate its VPC resources from production.

Limit `vpc:CreateVpc` to requests with `acs:RequestTag/cli-ci` set to
`github-aliyun-cli`. Require the same value for `acs:ResourceTag/cli-ci` on
`vpc:DeleteVpc`. Scope both actions to VPCs in the selected region.

The tests create and delete a tagged VPC. They list the
test bucket under `cli-ci/` and write, read, overwrite and delete an object
under `cli-ci/<session>/` using OSS V4. Session names include the workflow
run, attempt and runner OS. The HTTPS proxy test uses an unreachable loopback
port. No ECS, ECI or RAM administration is needed.

After a hard cancellation, check the VPC named after the session and the
matching object prefix for leftovers. Configure expiration on the test prefix.
The release workflow and its separate publishing identity are unchanged.
