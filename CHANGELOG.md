# CHANGE LOG

Release notes are also published at https://github.com/aliyun/aliyun-cli/releases. This file summarizes the major changes in each version.

### v3.7.8

17 cloud products had API changes. [Compare Meta snapshots](https://github.com/aliyun/aliyun-openapi-meta/compare/411170813a1165211199a35ae72fde998bc4e335...740e4bc8d184405ec6924250c785e8ae710260a3)

### v3.7.7

24 cloud products had API changes. [Compare Meta snapshots](https://github.com/aliyun/aliyun-openapi-meta/compare/67a082c1c06813b0830f2b74e70a07e90d749388...411170813a1165211199a35ae72fde998bc4e335)

### v3.7.6

17 cloud products had API changes. [Compare Meta snapshots](https://github.com/aliyun/aliyun-openapi-meta/compare/ce2b8b2f37eef0c30089f299c710508dbff1eef0...67a082c1c06813b0830f2b74e70a07e90d749388)

### v3.7.5

46 cloud products had API changes. [Compare Meta snapshots](https://github.com/aliyun/aliyun-openapi-meta/compare/cf2b21f163f5f8feb594c65167bc70997b0e438e...ce2b8b2f37eef0c30089f299c710508dbff1eef0)

Check whether these API removals affect your scripts.

- Agency (`2025-02-27`) — `LeadsDetail`, `LeadsList`, `LeadsProcessRecords`, `LeadsReportRecords`, `LeadsSubmitFeedback`.
- PaiStudio (`2022-01-12`) — `GetNodeMetrics`.

### v3.7.4

1 cloud product had API changes. [Compare Meta snapshots](https://github.com/aliyun/aliyun-openapi-meta/compare/12b45bbee6ccde637aa0a43bcc4d6c5365e5dd0e...cf2b21f163f5f8feb594c65167bc70997b0e438e)

### v3.7.3

17 cloud products had API changes. [Compare Meta snapshots](https://github.com/aliyun/aliyun-openapi-meta/compare/94df71d0eac14f54c76d9355f234c7fbb93b11ac...12b45bbee6ccde637aa0a43bcc4d6c5365e5dd0e)

Check whether these API removals affect your scripts.

- servicemesh (`2020-01-11`) — `AddVmAppToMesh`, `RemoveVmAppFromMesh`.

### v3.7.2

17 cloud products had API changes. [Compare Meta snapshots](https://github.com/aliyun/aliyun-openapi-meta/compare/4caa0f14896cdd7f7857d96e44b9f58c502bc95a...94df71d0eac14f54c76d9355f234c7fbb93b11ac)

Check whether these API removals affect your scripts.

- Dyvmsapi (`2017-05-25`) — `SingleCallByVideo`.

### v3.7.1

22 cloud products had API changes. [Compare Meta snapshots](https://github.com/aliyun/aliyun-openapi-meta/compare/97ca5791ab47ca34587eb2e1957186741b2b733e...4caa0f14896cdd7f7857d96e44b9f58c502bc95a)

Check whether these API removals affect your scripts.

- dataphin-public (`2026-11-30`) — `TestFirstAPI`.

### v3.7.0

- Fixed argument parsing so that an unknown option appearing after a complete JSON object or array parameter is reported as `unknown flag` with the actual flag name and known-flag guidance, instead of a JSON trailing-content error. Valid JSON, known options following the value, and genuinely malformed JSON keep their previous behavior.
- Refined local error classification for profile configuration and credential resolution failures: structured local error codes now distinguish configuration read/parse, profile, auth-mode/auth-field, and credential-fetch failures, and credential-service failures no longer carry nested API error codes or HTTP status codes in telemetry. In AI mode, credential-service and auth-field failures return a single structured JSON envelope with an actionable recovery hint.
- Added system-version fields to host telemetry: macOS full product version (`osVersion`), Windows major/minor version with build number and product type (`osVersion`, `osBuild`, `osProductType`), and the Linux kernel major/minor version (`linuxKernelVersion`). Values that cannot be obtained are omitted.
- Unified User-Agent reporting for `aliyun configure` background verification requests with the host User-Agent format.
- Upgraded `github.com/klauspost/compress` to v1.20.2 to fix a Zstd decompression panic/denial-of-service issue (GO-2026-6865).
- Bundled OpenAPI metadata remains at official snapshot `97ca5791ab47ca34587eb2e1957186741b2b733e`, the same baseline published with v3.6.8; v3.7.0 introduces no additional API additions, removals, or migrations.

#### API changes

No API changes relative to v3.6.8 (`97ca5791ab47ca34587eb2e1957186741b2b733e`). The API changes delivered with this metadata snapshot are recorded in the v3.6.8 section below.

### v3.6.8

10 cloud products had API changes. [Compare Meta snapshots](https://github.com/aliyun/aliyun-openapi-meta/compare/aeefa2238d97887bc998f6f446633e61ac87eeef...97ca5791ab47ca34587eb2e1957186741b2b733e)

Check whether these API removals affect your scripts.

- Dyvmsapi (`2017-05-25`) — `DegradeVideoFile`, `GetCallMediaType`, `GetTemporaryFileUrl`, `PauseVideoFile`, `PlayVideoFile`, `QueryVideoPlayProgress`, `ResumeVideoFile`, `UpgradeVideoFile`.

### v3.6.7

19 cloud products had API changes. [Compare Meta snapshots](https://github.com/aliyun/aliyun-openapi-meta/compare/8bf66d26550db93f246074b900baeab4a8fa83de...aeefa2238d97887bc998f6f446633e61ac87eeef)

### v3.6.6

19 cloud products had API changes. [Compare Meta snapshots](https://github.com/aliyun/aliyun-openapi-meta/compare/52faa391fab76557d26b96d2b9c8e8b01434b6e2...8bf66d26550db93f246074b900baeab4a8fa83de)

Check whether these API removals affect your scripts.

- Dyvmsapi (`2017-05-25`) — `ClinkAgentStatus`, `ClinkCdrObDetails`, `ClinkCreateClient`, `ClinkCreateEnterprisePause`, `ClinkCreateExten`, `ClinkDeleteClient`, `ClinkDeleteExten`, `ClinkDescribeCdrIb`, `ClinkDescribeCdrIbDetails`, `ClinkDescribeCdrOb`, `ClinkDescribeCdrObDetails`, `ClinkDescribeClient`, `ClinkDescribeQueue`, `ClinkDescribeRecordFileUrl`, `ClinkDetailCdrIb`, `ClinkListCdrIb`, `ClinkListCdrIbAgent`, `ClinkListCdrIbs`, `ClinkListCdrOb`, `ClinkListCdrObs`, `ClinkListClients`, `ClinkListEnterprisePauses`, `ClinkListExtens`, `ClinkListIvrNodes`, `ClinkUpdateClient`, `CloudCreateAgent`, `CloudListAssignedAgentGroup`, `CloudListExten`.

### v3.6.5

13 cloud products had API changes. [Compare Meta snapshots](https://github.com/aliyun/aliyun-openapi-meta/compare/ac4af8ef6f91fa5171a958d8ed5a9cee5c91644c...52faa391fab76557d26b96d2b9c8e8b01434b6e2)

Check whether these API removals affect your scripts.

- Dysmsapi (`2017-05-25`) — `ChangeSignatureQualification`.
- MaxCompute (`2022-01-04`) — `ListTenantObjectBindingsByAsync`.

### v3.6.4

20 cloud products had API changes. [Compare Meta snapshots](https://github.com/aliyun/aliyun-openapi-meta/compare/2b9b833afb8b1b6d7a5e77ecf437b6bc8d7abf1d...ac4af8ef6f91fa5171a958d8ed5a9cee5c91644c)

### v3.6.3

13 cloud products had API changes. [Compare Meta snapshots](https://github.com/aliyun/aliyun-openapi-meta/compare/d8754a527a918480fec497b689e7cbac42ad0f33...2b9b833afb8b1b6d7a5e77ecf437b6bc8d7abf1d)

### v3.6.2

49 cloud products had API changes. [Compare Meta snapshots](https://github.com/aliyun/aliyun-openapi-meta/compare/8139b8fbf4bfdf0d2dd69baa1d1f4e9782d8023a...d8754a527a918480fec497b689e7cbac42ad0f33)

Check whether these API removals affect your scripts.

- mssp (`2016-12-28`) — `CreateServiceWorkOrder`, `DisposeServiceWorkOrder`, `DisposeWorkTask`, `PageServiceCustomer`, `SendCustomEvent`.
- rtc (`2018-01-11`) — `UpdateRecordTask`.

### v3.6.1

- Updated the host CLI User-Agent to `1.0.0`.
- Refreshed the bundled OpenAPI metadata to snapshot `8139b8f`, adding 31 APIs and removing 1 across the bundled products.

#### API changes

New APIs (31) were added across `aidge`, `aiworkspace`, `alb`, `apig`, `bdrc`, `dysmsapi`, `vpc`, `vpcipam`, `winnexo`, and `yike`. Notable additions include the `bdrc` (`2023-08-08`) agent-session operations (`CreateAgentSession`, `SendAgentMessage`, `StreamAgentEvents`, `ListAgentEvents`, and related lifecycle calls) and two `yike` (`2026-07-07`) video-enhance operations (`SubmitVideoEnhanceJob`, `GetVideoEnhanceJob`).

The following API is no longer available in the bundled metadata:

| Product | API version | Removed API |
| --- | --- | --- |
| `agenthitldata` | `2026-08-10` | `GetApprovalDetail` |

### v3.6.0

- Added `--action allow` to `aliyun configure safety-policy add`, including in-place updates for an existing pattern; `forbid` remains an alias for `confirm` and the first-match ordering is unchanged.
- Fixed safety-policy to match on the user-supplied product name so that, under `--force`, locally unlisted products are no longer blocked incorrectly.
- Added `aliyun extension update` and unified update checks with `aliyun upgrade --check`; extensions now update explicitly instead of the previous silent `cliext` upgrade.
- Fixed OpenAPI V4 signing: the product code is normalized for case and large camelCase commands are supported; query parameters in ROA routes are only split when V4 signing applies.
- Hardened legacy API calls by rejecting lossy detached negative values, and surfaced `AccessDeniedDetail` details for AI-mode v1 errors.
- Unified default kebab-case connection (5s) and read (10s) timeouts, while keeping SSE requests exempt from the overall read deadline.
- Honored `--version` together with `--force` for RESTful two-argument commands.
- Refreshed the bundled OpenAPI metadata to snapshot `fa71c1e4`, adding 474 APIs. IMM commands continue to default to `2020-09-30` in both command styles.
- Corrected parameter examples in the bundled metadata so that help renders for six commands across alidns, domain, eflo-controller, and emr-serverless-spark.
- CI: each cloud integration job now uses its own private temporary OSS bucket.

#### API removals and version changes

The following 24 APIs are no longer available in the bundled CLI metadata. The last column shows how callers could reach each API in v3.5.4.

| Product | API version | Removed APIs | v3.5.4 usage |
| --- | --- | --- | --- |
| `datalake` | `2020-07-10` | `CancelQuery`, `GetQueryResult`, `RunMigrationWorkflow`, `Search`, `SearchAcrossCatalog`, `StopMigrationWorkflow`, `SubmitQuery` | Default version |
| `sae` | `2019-05-06` | `CreateWebApplication`, `DeleteWebApplication`, `DescribeWebApplication`, `ListWebApplications`, `StartWebApplication`, `StopWebApplication`, `UpdateWebApplication` | Default version |
| `rtc-white-board` | `2020-12-14` | `DescribeWhiteBoardRecordings` | Default version |
| `safconsole` | `2025-05-21` | `DescribePocTaskList` | Default version |
| `yike` | `2026-07-07` | `GetRemakeScriptJob`, `GetVideoRemakeJob`, `GetVideoRenderJob`, `SubmitRemakeScriptJob`, `SubmitVideoRemakeJob`, `SubmitVideoRenderJob` | Explicit version |
| `xtee` | `2021-09-10` | `DescribeQueryVariableDetail`, `DescribeQueryVariablePageList` | Explicit version |

QwenB2BChat now defaults to `2026-11-27`. If your scripts explicitly select `2026-11-05`, update them to `2026-11-27`. The new version includes all three API names from the retired version (`Chat`, `OpenService`, and `StreamVoice`).

### v3.5.4

- Migrated the default legacy OpenAPI transport to the Alibaba Cloud SDK V2 runtime, added V4 signing for kebab-case OpenAPI commands, and added global Alibaba Cloud endpoint suffix overrides.
- Added `--cli-input-json` for loading OpenAPI parameters from a JSON file and improved API and parameter suggestions by ranking more relevant results first.
- Added background update checks for the CLI and installed plugins, plus `aliyun upgrade --check` for on-demand checks. Updates still require an explicit install or upgrade action.
- Fixed endpoint handling for metadata commands, enabled proper streaming for DAS SSE APIs, and kept custom User-Agent segments consistent across OpenAPI execution paths.
- Kept `version`, `help`, and `configure` available when the CLI configuration file is invalid.
- Extended sensitive value redaction to nested form values and upstream MCP transport errors, and improved telemetry classification for built-in OSS commands.
- Clarified that `aliyun-reload` replaces the system disk and reinstalls the operating system. Before proceeding, it displays the target instance, region, and image and warns about data loss.

### v3.5.1

- Added a shared `schemaVersion: "v1"` to AI-mode OpenAPI and OSS error envelopes, and structured initial configuration-loading failures in AI mode. Preserved non-AI output, existing exit statuses, and the separately versioned OSS extension.

- Added opt-in built-in OSS JSON/JSONL listings with bounded pages and resumable cursors, structured errors with recovery guidance, and non-interactive confirmation handling. Added local validation and read-only plans for single-file uploads and single-object deletion, plus exclusive JSONL failure reports for `cp`/`sync`. See the [OSS automation guide](docs/en/oss.md) ([简体中文](docs/zh-CN/oss.md)) for supported operations and contract limits.
- Fixed the built-in OSS bridge to preserve option order and `--`, propagate parser and service errors, pass profile region/timeouts/retry budgets, and refresh host credentials at request time without appending resolved credentials to argv. Retry loops stop on permanent errors and ambiguous write failures, with jittered backoff for eligible retries. `aliyun oss update` now directs users to update the host CLI through its installation method.
- Added queryable product endpoints to machine-readable Help and case-insensitive product routing for in-process OpenAPI commands. Added `ALIBABA_CLOUD_CLI_AGENT_INTEGRATION` controls for automatic AI mode and expanded Agent detection and User-Agent identification.
- Hardened safety-policy parsing and environment overrides to fail closed on invalid configuration. Documented command-spelling matching, startup errors, and exit statuses; API aliases and PascalCase/kebab-case spellings remain separate policy matches.
- Fixed dry-run redaction for JSON, form bodies, and embedded JSON values based on body content, and limited legacy FNF request-signing compatibility to the intended products.
- Hardened plugin archive extraction, package replacement, and download URL diagnostics. Newly installed metadata plugins can now execute in the current process.
- Fixed installation to prefer native macOS architecture packages and reject incomplete release downloads. Prerelease versions no longer update the stable latest pointer; expanded required CI checks to cover CLI extensions and cross-platform behavior.

### v3.5.0

- Introduced a unified OpenAPI runtime backed by canonical, bundled metadata, with lazy loading and consistent behavior across built-in and plugin-provided APIs.
- Added lowercase kebab-case commands and parameters alongside the existing PascalCase syntax, while preserving legacy command compatibility and improving command, API, and parameter validation.
- Added versioned machine-readable Help with `--cli-output json`, including hierarchical request/response sections, Help search, response schemas, query examples, and navigation hints for automation.
- Added agent-aware AI mode with structured error output, spelling suggestions, actionable recovery guidance, and safer fail-closed handling for invalid safety-policy files.
- Improved OpenAPI request construction for RPC, ROA, form data, paths, arrays, maps, nested composite parameters, direct bodies, API versions, and endpoint resolution.
- **Breaking change:** Aligned the product catalog and API versions with the public OpenAPI portal by removing the retired `acm`, `aigen`, `Ddi`, `scdn`, `scsp`, `viapi-regen`, and `WebPlus` products, and replacing the unavailable legacy API versions used by PascalCase commands for `Domain` (`2016-05-11`) and `Qualitycheck` (`2016-08-01`) with `2018-01-29` and `2019-01-15`, respectively. The retired products and legacy API versions are no longer available; existing scripts must migrate to supported products and API versions.
- Expanded plugin metadata and installation support, enforced minimum CLI versions, and hardened plugin names and installation paths against directory traversal.
- Hardened the MCP proxy by redacting sensitive logs and bounding request, connection, and upstream-header resource usage without terminating established SSE streams; also added finite CloudSSO HTTP timeouts and safer response handling.
- Added comprehensive English and Simplified Chinese documentation for configuration, usage, plugins, MCP, OpenTelemetry, and machine-facing interfaces.
- Upgraded the minimum Go version to 1.25.14, refreshed security-sensitive dependencies, and strengthened CI and release validation for the runtime and packed metadata.

### v3.0.0 GA Version

- refactoring cli package design, support composite flag with fields
- refactoring openapi package design, make it more extensible
- support `--quiet` flag
- support `--dryrun` flag
- support `aliyun oss --profile xxx`

### 0.81

- support `--output`
- support `--waiter`
- use `go -ldflags` to enable single Version in Makefile

### 0.80

- support auto completion for zsh/bash
- fix bugs for RepeatList parameter
- refactoring RamRoleArn and EcsRamRole authenticate flow
- oss command can support RamRoleArn and EcsRamRole authenticate mode
- oss command can support --profile and other configure flags

### 0.70

- integrate `ossutil` toolset with aliyun-cli
- optimize `--help` command messages
- config flags (such as ak, profile, sts) can used with openapi call
- support `configure delete`
- fix bug with restful force call

### 0.61

- support --all-pages flags to merge pager APIs

### 0.60

- support suggestions
- optimized error and help message
- integrate more completion of metadata
- fix some caller bugs

### 0.50

- support i18n `aliyun-openapi-meta`
- full support `configure [get|set|list]` command
- optimize help
- support `--quiet` flag

### 0.33

- fix bug for error processing when rpc/restful call
- auto add Content-Type header for restful call

### 0.32

- auto migrate legacy settings

### 0.31

- fix bug of check parameters, skip Action, Region parameters
- support `aliyun configure list` command

### 0.30

- integrate with 64 products meta
- implemented help command for product and api
- support fully certificated mode AK|StsToken|RamRoleArn|EcsRamRole|RsaKeyPair,

### 0.16

- support --content-type flag to set Header
- support --body-file flat to use file as body input

### 0.15

- support ecs-ram-role
- fix cross platform build problem
- test after configure

### 0.12

- fix bug for configure
- ignore case of ProductName

### 0.11

- Support simple ROA call

### 0.1

- Refactoring with golang
- Basic configure
- Auto endpoint locator
- 2018.1.11
