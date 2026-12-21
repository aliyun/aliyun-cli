# Aliyun CLI 遥测数据采集说明

[文档索引](../README.md) | [English](../en/telemetry.md)

## 数据采集说明

阿里云 CLI 遥测默认开启。CLI 会在命令执行结束后采集结构化的使用信息，并通过后台进程经 HTTPS 发送至阿里云，用于分析功能使用情况、兼容性、执行结果和性能，改进产品稳定性与易用性。

采集范围包括普通命令、认证配置和插件管理等操作，也包括没有发起云端 API 请求的本地执行结果。关闭遥测不影响正常命令功能。

## 采集哪些信息

以下列出遥测事件中的字段及含义。部分字段仅在相应命令或运行环境中提供；命令、环境和插件属性存放在事件的 `attributes` 对象中。

| 类别 | 字段 | 说明 |
| --- | --- | --- |
| 事件信息 | `schemaVersion`、`eventId`、`eventType`、`timestamp` | 数据格式版本、每条事件随机生成的 ID、事件类别和命令完成时间。 |
| 客户端信息 | `clientName`、`clientVersion` | 客户端名称和 CLI 版本。 |
| OpenAPI 运行时 | `openapiRuntimeVersion` | `aliyun-openapi-runtime` 的版本，仅在使用该运行时处理命令时记录。 |
| 安装实例标识 | `instanceId` | 在本机随机生成的安装实例标识，不基于账号或硬件信息生成；可通过 `purge` 重置。 |
| 命令信息 | `commandType`、`command`、`parameterNames` | 命令实现类型、命令及子命令名称、命名参数的名称；不记录业务参数值。 |
| 执行结果 | `status`、`durationMs`、`localErrorCode`、`apiErrorCode`、`httpStatusCode` | 执行结果、命令执行耗时、结构化错误码和 HTTP 状态码；不记录错误文案。 |
| 系统环境 | `os`、`arch`、`goVersion`、`osVersion`、`osBuild`、`osProductType`、`linuxKernelVersion`、`linuxDistroName`、`linuxDistroId`、`linuxDistroVersion` | 操作系统、CPU 架构、Go 运行时版本及适用时的系统版本与 Linux 发行版信息。macOS 的 `osVersion` 为完整产品版本（如 `12.7.6`）；Windows 的 `osVersion` 为主次版本、`osBuild` 为构建号、`osProductType` 为产品类型（`workstation`、`server` 或 `domain_controller`）；Linux 的 `linuxKernelVersion` 仅记录当前运行环境的内核主次版本（如 `5.15`），不包含补丁版本及构建后缀。系统版本信息获取失败时，省略对应字段。 |
| 终端环境 | `shellType`、`stdinIsTTY`、`locale` | Shell 类型、标准输入是否连接终端、语言及编码设置。 |
| 环境变量名称 | `environmentVariableNames` | 只记录符合格式限制的 `ALIBABA_CLOUD_` 前缀环境变量名称；不记录这些变量的值。 |
| 配置与集成 | `authMode`、`authModeSource`、`aiModeEnabled`、`agentName` | 认证模式、配置模式的选择来源、是否开启 AI 模式，以及识别到的已知 Agent 类型；不包含认证凭据。 |
| 插件信息 | `plugin`、`pipeline` | 已安装插件的名称和版本，以及适用时的内部插件分类标记。 |
| 插件管理 | `operation`、`pluginNames`、`fromVersion`、`toVersion`、`pluginType`、`inner`、`sourceType` | 插件管理操作、涉及的插件名称和版本、插件类型与属性、安装来源类别；不记录安装包路径、下载 URL 或源码地址。 |

## 不采集哪些信息

上述结构化遥测事件不采集以下内容：

- AccessKey ID、AccessKey Secret、SecurityToken、Bearer Token、Cookie、密码等凭据。
- 阿里云账号 ID、UID、员工账号、邮箱、用户名、主机名、MAC 地址或硬件设备标识。
- 业务参数值、完整命令行、`ALIBABA_CLOUD_` 环境变量的值或完整环境变量转储。
- 本地文件路径、文件内容、SQL、模板、请求正文、服务响应正文或命令输出。
- 错误文案、错误摘要和调用堆栈。
- 会话 ID、终端 ID、父进程 ID、OpenAPI 或网关 RequestId、遥测接口响应 RequestId。
- 当前 Profile 配置的云地域、客户端 IP 字段。

这里的范围是 CLI 构造并上传的遥测事件，不涵盖网络接入层日志或您主动调用云服务时发送的业务请求。遥测接口响应中的 `requestId` 和 `telemetryRequestId` 仅用于本地诊断日志。

## User-Agent 数据采集

从阿里云 CLI 3.6.1 起，CLI 会在每个云 API 请求中发送 User-Agent 请求头。遥测在命令结束后由后台上传，而 User-Agent 随请求本身发送，用于描述客户端环境与请求上下文。阿里云使用它定位客户端版本和运行环境的兼容性问题、改进 AI 编程场景的使用体验，并为特定的 Agent 工具适配 CLI 行为。

User-Agent 携带以下信息：

| 类别 | 说明 |
| --- | --- |
| 客户端与运行环境 | 操作系统、CPU 架构、CLI 版本、插件名称与版本、依赖组件版本、命令执行方式，以及 API 定义数据来自内置元数据还是插件。 |
| Agent 标识 | 根据环境变量识别发起调用的 AI 工具（例如 Cursor、Claude Code），只上报固定名称，不采集环境变量的值。CLI 据此自动开启 AI 模式、定位兼容性问题并改进用户体验。 |
| 凭证获取方式 | 获取凭证的方式，例如从配置文件读取 AccessKey 或扮演角色获取临时凭证；仅上报来源类型，不采集凭证值。 |
| 请求行为 | 同步或异步调用、自动分页、状态等待，以及请求所用服务地址（Endpoint）是用户指定还是自动解析。 |
| MCP 来源 | 请求是否由阿里云官方 MCP 工具触发。 |
| AI 模式 | 是否开启 AI 模式，以及开启方式（命令参数、环境变量、配置文件、Agent 自动开启或默认开启）。 |

### 自定义 User-Agent

可以通过以下任一方式在 User-Agent 末尾追加自定义标识：

- 环境变量 `ALIBABA_CLOUD_USER_AGENT`。
- 命令参数 `--user-agent`。
- AI 模式配置文件中的 `user_agent` 字段。

每种方式设置的内容最长保留 256 字节，仅保留可打印 ASCII 字符，其余字符会被过滤；多份输入按上述顺序用一个空格连接。

请勿在自定义内容中填写凭证、账号身份等敏感信息。

一条请求的 User-Agent 由多个部分拼接而成。例如，设置自定义内容 `team/blue` 后：

```text
AlibabaCloud (darwin; arm64) Golang/1.26.9 Core/1.63.22 Aliyun-CLI/3.6.1 acua/1.0.0 (c=3.6.1;r=i;a=b;cp=c,a;as=n) acuc/0.1 (team/blue)
```

`acua` 块承载上述官方采集信息；`acuc` 块承载自定义内容，未设置自定义内容时省略该块。

User-Agent 不包含凭证、账号身份信息、硬件或主机标识、会话或进程标识、请求 ID、业务数据、请求或响应正文、错误信息、本地路径、Profile 配置的地域以及客户端 IP 字段。

## 如何管理遥测

遥测设置作用于同一用户配置目录中的所有 Profile，统一控制普通命令和内部插件的遥测。

| 操作 | 命令 |
| --- | --- |
| 查看基础配置 | `aliyun configure telemetry show` |
| 关闭遥测 | `aliyun configure telemetry disable` |
| 重新开启遥测 | `aliyun configure telemetry enable` |

`show` 的输出示例：

```json
{
  "enabled": true,
  "environment_disabled": false,
  "config_file": "/Users/example/.aliyun/telemetry.json"
}
```

`enabled` 表示本地开关，`environment_disabled` 表示是否被环境变量禁用，`config_file` 是配置文件路径。只有 `enabled` 为 `true` 且 `environment_disabled` 为 `false` 时，开关才允许采集。

也可以通过环境变量禁用遥测，适合脚本、CI 或无需写入配置的环境。

macOS / Linux Shell：

```sh
export ALIBABA_CLOUD_CLI_TELEMETRY_DISABLE=1
```

PowerShell：

```powershell
$env:ALIBABA_CLOUD_CLI_TELEMETRY_DISABLE = "1"
```

环境变量的值为 `1`、`true` 或 `yes` 时禁用遥测，不区分大小写。设为 `0`、`false`、`no` 或移除该变量，只撤销环境变量禁用，不会覆盖本地关闭设置。执行 `enable` 后，如果环境变量仍要求禁用，遥测仍保持关闭。

需要重新开启时，先移除环境变量，再执行 `aliyun configure telemetry enable`：

```sh
unset ALIBABA_CLOUD_CLI_TELEMETRY_DISABLE
aliyun configure telemetry enable
```

```powershell
Remove-Item Env:ALIBABA_CLOUD_CLI_TELEMETRY_DISABLE -ErrorAction SilentlyContinue
aliyun configure telemetry enable
```

## 本地数据与清理

遥测使用以下本地文件。`~` 表示用户主目录；Windows 上对应用户目录下的 `.aliyun` 文件夹。

| 路径 | 用途 |
| --- | --- |
| `~/.aliyun/telemetry.json` | 保存是否开启遥测的设置。 |
| `~/.aliyun/telemetry-instance-id` | 保存随机生成的安装实例标识。 |
| `~/.aliyun/telemetry-cache/` | 保存交给后台上传进程处理的临时事件文件。 |
| `~/.aliyun/logs/telemetry.log` | 保存本地遥测诊断日志。 |

临时事件文件用于本地进程之间交接数据，不是完整命令日志。

`telemetry.log` 自动记录采集、事件落盘和上传的状态及固定失败原因，采用 JSON Lines 格式。可通过时间、进程 ID 和 `eventId` 关联各阶段，定位事件未生成、落盘失败或上传失败等问题；上传记录还包含适用时的 HTTP 状态码、耗时，以及服务端响应中经过校验的 `requestId` 和 `telemetryRequestId`，未收到响应时不记录这些字段。日志仅保存在本地，不包含命令行、业务参数值、凭据、业务文件路径、请求或响应正文，以及原始错误文案。

单个日志达到 10 MiB 时轮转，最多保留 5 个备份（`telemetry.log.1` 至 `telemetry.log.5`）。诊断日志写入失败不影响命令执行。

本地诊断日志默认开启，可通过独立环境变量停止写入，不影响遥测事件的采集、落盘和上传：

```sh
export ALIBABA_CLOUD_CLI_TELEMETRY_LOG_DISABLE=1
```

```powershell
$env:ALIBABA_CLOUD_CLI_TELEMETRY_LOG_DISABLE = "1"
```

移除该变量即可恢复本地诊断日志写入。

清理本地缓存并重置安装实例标识：

```sh
aliyun configure telemetry purge
```

`purge` 保留当前遥测开关设置和本地诊断日志。如果遥测仍开启，后续符合采集条件的命令会生成新的随机标识。

如果希望关闭遥测并清理事件缓存，依次执行：

```sh
aliyun configure telemetry disable
aliyun configure telemetry purge
```
