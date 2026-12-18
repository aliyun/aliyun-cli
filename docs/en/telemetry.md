# Alibaba Cloud CLI telemetry data collection

[Documentation index](../README.md) | [简体中文](../zh-CN/telemetry.md)

## About data collection

Alibaba Cloud CLI telemetry is enabled by default. After command execution, the CLI collects structured usage information and sends it to Alibaba Cloud over HTTPS from a background process. This information helps analyze feature usage, compatibility, execution results, and performance to improve product reliability and usability.

Collection covers operations such as ordinary commands, credential configuration, and plugin management, including local execution results that do not involve a cloud API request. Disabling telemetry does not affect normal CLI functionality.

## What information is collected

The following table lists the event fields and their meanings. Some fields are present only for the relevant command or environment. Command, environment, and plugin properties are contained in the event's `attributes` object.

| Category | Fields | Description |
| --- | --- | --- |
| Event information | `schemaVersion`, `eventId`, `eventType`, `timestamp` | Data format version, a randomly generated ID for each event, event category, and command completion time. |
| Client information | `clientName`, `clientVersion` | Client name and CLI version. |
| OpenAPI runtime | `openapiRuntimeVersion` | Version of `aliyun-openapi-runtime`, present only when this runtime handles the command. |
| Installation identifier | `instanceId` | An installation identifier generated randomly on your machine. It is not derived from an account or hardware information and can be reset with `purge`. |
| Command information | `commandType`, `command`, `parameterNames` | Command implementation type, command and subcommand names, and named parameter names. Business parameter values are not recorded. |
| Execution results | `status`, `durationMs`, `localErrorCode`, `apiErrorCode`, `httpStatusCode` | Execution outcome, command execution duration, structured error codes, and HTTP status codes. Error message text is not recorded. |
| System environment | `os`, `arch`, `goVersion`, `osVersion`, `osBuild`, `osProductType`, `linuxKernelVersion`, `linuxDistroName`, `linuxDistroId`, `linuxDistroVersion` | Operating system, CPU architecture, Go runtime version, and system version and Linux distribution information where applicable. On macOS, `osVersion` is the full product version (for example `12.7.6`); on Windows, `osVersion` is the major and minor version, `osBuild` is the build number, and `osProductType` is the product type (`workstation`, `server`, or `domain_controller`); on Linux, `linuxKernelVersion` records only the major and minor kernel version of the current runtime environment (for example `5.15`), excluding patch versions and build suffixes. When system version information cannot be obtained, the corresponding fields are omitted. |
| Terminal environment | `shellType`, `stdinIsTTY`, `locale` | Shell type, whether standard input is connected to a terminal, and language and encoding settings. |
| Environment variable names | `environmentVariableNames` | Only names with the `ALIBABA_CLOUD_` prefix that meet format restrictions. The values of these variables are not recorded. |
| Configuration and integrations | `authMode`, `authModeSource`, `aiModeEnabled`, `agentName` | Authentication mode, how the mode was selected during configuration, whether AI mode is enabled, and a recognized agent type. These fields do not contain credentials. |
| Plugin information | `plugin`, `pipeline` | Installed plugin name and version, plus an internal-plugin classification marker where applicable. |
| Plugin management | `operation`, `pluginNames`, `fromVersion`, `toVersion`, `pluginType`, `inner`, `sourceType` | Plugin management operation, relevant plugin names and versions, plugin type and attributes, and installation source category. Package paths, download URLs, and source repository addresses are not recorded. |

## What information is not collected

The structured telemetry events described above do not collect:

- Credentials such as AccessKey IDs, AccessKey secrets, SecurityTokens, bearer tokens, cookies, or passwords.
- Alibaba Cloud account IDs, UIDs, employee accounts, email addresses, usernames, hostnames, MAC addresses, or hardware identifiers.
- Business parameter values, complete command lines, values of `ALIBABA_CLOUD_` environment variables, or full environment dumps.
- Local file paths, file contents, SQL, templates, request bodies, service response bodies, or command output.
- Error message text, error summaries, or stack traces.
- Session IDs, terminal IDs, parent process IDs, OpenAPI or gateway request IDs, or request IDs returned by the telemetry endpoint.
- The cloud region configured in the current profile or a client IP address field.

This scope applies to the telemetry events constructed and uploaded by the CLI. It does not cover network access logs or business requests you explicitly send to cloud services. The telemetry endpoint's response `requestId` and `telemetryRequestId` are used only in local diagnostic logs.

## User-Agent data collection

Starting with Alibaba Cloud CLI 3.6.1, the CLI sends a User-Agent header with every cloud API request. Telemetry is uploaded after a command finishes, while the User-Agent is sent with the request itself and describes the client environment and request context. Alibaba Cloud uses it to identify client version and runtime compatibility issues, improve the AI programming experience, and adapt CLI behavior for specific agent tools.

The User-Agent carries the following information:

| Category | Description |
| --- | --- |
| Client and runtime | Operating system, CPU architecture, CLI version, plugin name and version, dependency versions, how the command is executed, and whether API definition data comes from the built-in metadata or a plugin. |
| Agent identity | The AI tool that initiated the call (for example, Cursor or Claude Code), recognized from environment variables. Only a fixed name is reported; variable values are not collected. The CLI uses it to enable AI mode automatically, diagnose compatibility issues, and improve the user experience. |
| Credential source | How credentials are obtained, such as reading an AccessKey from a configuration file or assuming a role for temporary credentials. Only the source type is reported; credential values are not collected. |
| Request behavior | Synchronous or asynchronous calls, automatic pagination, status waiting, and whether the endpoint was specified by the user or resolved automatically. |
| MCP origin | Whether the request was triggered by an official Alibaba Cloud MCP tool. |
| AI mode | Whether AI mode is enabled and how it was enabled (command option, environment variable, configuration file, automatic agent detection, or default). |

### Custom User-Agent

You can append your own identifier to the User-Agent. Set it with any of the following:

- The `ALIBABA_CLOUD_USER_AGENT` environment variable.
- The `--user-agent` command option.
- The `user_agent` field in the AI mode configuration file.

Each value keeps at most 256 bytes and only printable ASCII characters; other characters are removed. Multiple values are joined with a single space in the order above.

Do not put credentials, account identities, or other sensitive information in custom User-Agent content.

A request's User-Agent combines several parts. For example, with the custom content `team/blue`:

```text
AlibabaCloud (darwin; arm64) Golang/1.26.9 Core/1.63.22 Aliyun-CLI/3.6.1 acua/1.0.0 (c=3.6.1;r=i;a=b;cp=c,a;as=n) acuc/0.1 (team/blue)
```

The `acua` block carries the official client information described above. The `acuc` block carries custom content and is omitted when no custom content is set.

The User-Agent does not carry credentials, account identity information, hardware or host identifiers, session or process identifiers, request IDs, business data, request or response bodies, error messages, local paths, the profile region, or a client IP field.

## Manage telemetry

Telemetry settings apply across profiles in the same user's configuration directory and control telemetry for both ordinary commands and internal plugins.

| Action | Command |
| --- | --- |
| View basic configuration | `aliyun configure telemetry show` |
| Disable telemetry | `aliyun configure telemetry disable` |
| Enable telemetry again | `aliyun configure telemetry enable` |

Example output from `show`:

```json
{
  "enabled": true,
  "environment_disabled": false,
  "config_file": "/Users/example/.aliyun/telemetry.json"
}
```

`enabled` is the local setting, `environment_disabled` indicates whether an environment variable disables telemetry, and `config_file` is the configuration file path. The settings allow collection only when `enabled` is `true` and `environment_disabled` is `false`.

You can also disable telemetry with an environment variable, which is useful for scripts, CI, or environments where you do not want to write configuration.

macOS / Linux shell:

```sh
export ALIBABA_CLOUD_CLI_TELEMETRY_DISABLE=1
```

PowerShell:

```powershell
$env:ALIBABA_CLOUD_CLI_TELEMETRY_DISABLE = "1"
```

The values `1`, `true`, and `yes` disable telemetry, case-insensitively. Setting the variable to `0`, `false`, or `no`, or removing it, only removes the environment override; it does not override a disabled local setting. If the environment variable still disables telemetry, running `enable` will not make collection active.

To enable telemetry again, first remove the environment variable, then run `aliyun configure telemetry enable`:

```sh
unset ALIBABA_CLOUD_CLI_TELEMETRY_DISABLE
aliyun configure telemetry enable
```

```powershell
Remove-Item Env:ALIBABA_CLOUD_CLI_TELEMETRY_DISABLE -ErrorAction SilentlyContinue
aliyun configure telemetry enable
```

## Local data and cleanup

Telemetry uses the following local files. `~` denotes the user's home directory; on Windows, these files are in the `.aliyun` folder under the user directory.

| Path | Purpose |
| --- | --- |
| `~/.aliyun/telemetry.json` | Stores whether telemetry is enabled. |
| `~/.aliyun/telemetry-instance-id` | Stores the randomly generated installation identifier. |
| `~/.aliyun/telemetry-cache/` | Stores temporary event files for the background uploader. |
| `~/.aliyun/logs/telemetry.log` | Stores local telemetry diagnostics. |

Temporary event files pass data between local processes; they are not complete command logs.

`telemetry.log` automatically records collection, event persistence, and upload status with fixed failure reasons in JSON Lines format. Use timestamps, process IDs, and `eventId` to correlate stages and identify events that were not generated, could not be saved, or failed to upload. Upload records also include HTTP status codes, duration, and validated response identifiers (`requestId` and `telemetryRequestId`) where supplied by the server; these identifiers are omitted when no response is received. These logs stay local and contain no command lines, business parameter values, credentials, business file paths, request or response bodies, or raw error messages.

Logs rotate at 10 MiB per file, retaining up to 5 backups (`telemetry.log.1` through `telemetry.log.5`). Diagnostic logging failures do not affect command execution.

Local diagnostic logging is enabled by default. Use this independent environment variable to stop writing logs without affecting telemetry event collection, persistence, or upload:

```sh
export ALIBABA_CLOUD_CLI_TELEMETRY_LOG_DISABLE=1
```

```powershell
$env:ALIBABA_CLOUD_CLI_TELEMETRY_LOG_DISABLE = "1"
```

Remove the variable to resume local diagnostic logging.

To clear the local cache and reset the installation identifier:

```sh
aliyun configure telemetry purge
```

`purge` preserves your telemetry setting and local diagnostic logs. If telemetry remains enabled, a later eligible command generates a new random identifier.

To disable telemetry and clear cached events, run:

```sh
aliyun configure telemetry disable
aliyun configure telemetry purge
```
