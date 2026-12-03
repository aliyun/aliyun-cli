# 配置与凭证

[文档索引](../README.md) | [English](../en/configuration.md)

阿里云 CLI 默认将具名 Profile 保存在 `~/.aliyun/config.json`。

遥测设置与采集范围见[遥测数据采集](./telemetry.md)。

自动更新检测、关闭开关和 `aliyun upgrade --check` 见[更新检测](./update-check.md)。

## 创建和管理 Profile

本地交互使用推荐从 OAuth 开始：

```sh
aliyun configure --mode OAuth --profile default
```

需要交互式创建基础 AK Profile 时，可以运行 `aliyun configure`。为新 Profile 配置且没有指定模式时，CLI 使用 AK 模式：

```text
$ aliyun configure --profile default
Configuring profile 'default' in 'AK' authenticate mode...
Access Key Id []: <AccessKeyId>
Access Key Secret []: <AccessKeySecret>
Default Region Id []: cn-hangzhou
Default Output Format [json]: json (Only support json)
Default Language [zh|en] zh:
Saving profile[default] ...Done.
```

Profile 管理命令：

```sh
aliyun configure list
aliyun configure get --profile default
aliyun configure switch --profile default
aliyun configure delete --profile old-profile
```

在 API 命令中使用 `--profile <名称>`，或设置 `ALIBABA_CLOUD_PROFILE`，可以选择 Profile 而不修改默认值：

```sh
aliyun ecs DescribeRegions --profile production
export ALIBABA_CLOUD_PROFILE=production
```

## 凭证模式

| 模式 | 适用场景 |
| --- | --- |
| `OAuth` | 本地用户交互登录，避免保存长期 AccessKey |
| `CloudSSO` | 阿里云 CloudSSO 人员身份访问，支持多 profile 共享 session |
| `AK` | 静态 AccessKey ID 和 Secret；仅在无法使用更安全方式时采用 |
| `StsToken` | 已签发的临时 AccessKey 和 SecurityToken；不会自动续期 |
| `RamRoleArn` | 使用 AccessKey 身份扮演 RAM 角色 |
| `ChainableRamRoleArn` | 使用另一个 CLI Profile 作为源身份扮演 RAM 角色 |
| `EcsRamRole` | 从 ECS 实例 RAM 角色获取凭证 |
| `OIDC` | 使用 OIDC Token 换取角色凭证，常用于工作负载或 CI |
| `External` | 执行本地程序并从 JSON 输出读取凭证 |
| `CredentialsURI` | 从 HTTP 地址获取凭证 |
| `BearerToken` | 为支持 Bearer 认证的 API 提供 Token |
| `Anonymous` | 不使用凭证调用，仅适用于允许匿名访问的 API |

各模式支持的字段可以通过 `aliyun configure --help` 查看。

## 非交互配置

下面的示例在无提示的情况下写入 AK Profile：

```sh
aliyun configure set \
  --profile ci \
  --mode AK \
  --access-key-id '<AccessKeyId>' \
  --access-key-secret '<AccessKeySecret>' \
  --region cn-hangzhou \
  --language zh
```

不要把真实密钥写进脚本、Shell 历史、源码仓库或 Issue。优先使用密钥管理系统注入、工作负载身份或临时凭证。

## STS 临时凭证

已经获得三个临时凭证字段时，可以使用 `StsToken`：

交互式配置示例：

```text
$ aliyun configure --mode StsToken --profile StsProfile
Configuring profile 'StsProfile' in 'StsToken' authenticate mode...
Access Key Id []: STS.NUr5xxxxx
Access Key Secret []: 7Bshxxxxx
Sts Token []: CAISxxxxxxxxxxxxxxxx...
Default Region Id []: cn-hangzhou
Default Output Format [json]: json (Only support json)
Default Language [zh|en] zh:
Saving profile[StsProfile] ...Done.
```

非交互式配置示例：

```sh
aliyun configure set \
  --profile StsProfile \
  --mode StsToken \
  --access-key-id STS.NUr5xxxxx \
  --access-key-secret 7Bshxxxxx \
  --sts-token CAISxxxxxxxxxxxxxxxx... \
  --region cn-hangzhou
```

该模式不会自动续期。凭证过期后需要重新配置，或者改用可续期的 `RamRoleArn`、`EcsRamRole`、`OIDC` 等身份模式。

也可以通过环境变量补全 Profile 中缺失的凭证字段：

```sh
export ALIBABA_CLOUD_ACCESS_KEY_ID="STS.xxx"
export ALIBABA_CLOUD_ACCESS_KEY_SECRET="temporary-secret"
export ALIBABA_CLOUD_SECURITY_TOKEN="security-token"
```

更多说明见：[配置 StsToken 临时凭证](https://help.aliyun.com/zh/cli/temporary-security-credentials-sts-token)。

## 角色与工作负载凭证

### RAM 角色扮演

`RamRoleArn` 使用基于 AccessKey 的身份调用 AssumeRole，换取临时凭证：

```text
$ aliyun configure --mode RamRoleArn --profile subaccount
Configuring profile 'subaccount' in 'RamRoleArn' authenticate mode...
Access Key Id []: <AccessKeyId>
Access Key Secret []: <AccessKeySecret>
Sts Region []: cn-hangzhou
Ram Role Arn []: acs:ram::<账号ID>:role/<角色名>
Role Session Name []: aliyun-cli
Expired Seconds []: 900
Default Region Id []: cn-hangzhou
Default Output Format [json]: json (Only support json)
Default Language [zh|en] zh:
Saving profile[subaccount] ...Done.
```

### ECS 实例角色

`EcsRamRole` 从当前 ECS 实例绑定的 RAM 角色获取凭证：

```sh
aliyun configure --mode EcsRamRole --profile ecs-role
```

### 链式 RAM 角色

`ChainableRamRoleArn` 使用已有 Profile 作为源身份，再扮演配置的 RAM 角色：

```sh
aliyun configure set \
  --profile chained-role \
  --mode ChainableRamRoleArn \
  --source-profile source-profile \
  --ram-role-arn 'acs:ram::<账号ID>:role/<角色名>' \
  --role-session-name aliyun-cli
```

对应的 Profile 关系如下：

```json
{
  "profiles": [
    {
      "name": "chained-role",
      "mode": "ChainableRamRoleArn",
      "ram_role_arn": "acs:ram::<账号ID>:role/<角色名>",
      "ram_session_name": "aliyun-cli",
      "source_profile": "source-profile"
    },
    {
      "name": "source-profile",
      "mode": "AK",
      "access_key_id": "<AccessKeyId>",
      "access_key_secret": "<AccessKeySecret>"
    }
  ]
}
```

### OIDC 工作负载身份

在支持 OIDC 的 CI 或工作负载环境中，需要配置 Provider ARN、Token 来源、RAM 角色 ARN 和会话名称：

```text
$ aliyun configure --mode OIDC --profile oidc-profile
Configuring profile 'oidc-profile' in 'OIDC' authenticate mode...
OIDC Provider ARN []: acs:ram::<账号ID>:oidc-provider/<Provider名称>
OIDC Token File []: /path/to/oidc-token
RAM Role ARN []: acs:ram::<账号ID>:role/<角色名>
Role Session Name []: aliyun-cli
Default Region Id []: cn-hangzhou
Default Output Format [json]: json (Only support json)
Default Language [zh|en] zh:
Saving profile[oidc-profile] ...Done.
```

#### 选择 Token 来源

- **Token 文件（推荐）。** `--oidc-token-file` 在每次请求时从文件读取 Token。请只允许 CLI 运行用户读取该文件（例如 `chmod 600`），典型来源是工作负载投射的 ServiceAccount Token 或运行时挂载的 CI Secret。Token 不会进入命令行，也不会写入 Profile 文件。
- **直接值。** `--oidc-token-value` 便于用假 Token 做一次性验证。该值会成为 argv 的一部分，因此也会出现在 Shell 历史、`ps` 输出、终端回滚缓冲和 CI 日志中。使用 `aliyun configure set` 时还会把它以明文写入 Profile JSON；配置文件写入权限为 `0600`，但内容未加密。
- **环境变量注入。** 在 CI 任务环境中设置 `ALIBABA_CLOUD_OIDC_TOKEN` 或 `ALIBABA_CLOUD_OIDC_TOKEN_FILE`，不要把值放进命令行，也不要让它出现在任务日志中。

使用 Token 文件的非交互式配置：

```sh
aliyun configure set --profile oidc-profile --mode OIDC \
  --region cn-hangzhou \
  --oidc-provider-arn 'acs:ram::<账号ID>:oidc-provider/<Provider名称>' \
  --oidc-token-file /var/run/secrets/oidc/token \
  --ram-role-arn 'acs:ram::<账号ID>:role/<角色名>' \
  --role-session-name aliyun-cli
```

> **残留环境变量可能覆盖 Token 文件。** 直接指定的 Token 优先于 Token 文件，而只要 Profile 中没有保存 Token，`ALIBABA_CLOUD_OIDC_TOKEN` 就会被采用。若该变量仍被导出，已配置的 Token 文件会被忽略。依赖文件前先检查并清除它：
>
> ```sh
> echo "${ALIBABA_CLOUD_OIDC_TOKEN:+set}"
> unset ALIBABA_CLOUD_OIDC_TOKEN
> ```
>
> 示例、脚本和测试数据中只使用假 Token，例如 `header.payload.signature`。

## 交互式身份登录

### OAuth

远程机器没有浏览器时，使用手动回调模式：

```sh
aliyun configure --mode OAuth --profile oauth-profile --no-browser
```

在另一台设备的浏览器中打开授权链接，登录后复制地址栏中的完整回调 URL
（包含 `code` 和 `state`），粘贴回当前终端。回调页面提示连接失败不影响此操作。
CLI 会校验回调地址和本次登录的 `state`，再通过 PKCE 兑换凭证。
此模式不监听本地端口、不需要端口转发；按 Ctrl+C 可取消。`--no-browser` 仅适用于 OAuth。


OAuth 会打开基于浏览器的登录流程，并将获得的临时凭证保存到 Profile：

```text
$ aliyun configure --mode OAuth --profile oauth-profile
Configuring profile 'oauth-profile' in 'OAuth' authenticate mode...
OAuth Site Type (CN: 0 or INTL: 1, default: CN): 0
请在浏览器中打开命令显示的地址并完成授权。
OAuth configuration completed.
Default Region Id []: cn-hangzhou
Saving profile[oauth-profile] ...Done.
```

### CloudSSO

CloudSSO 支持多个 profile 共享同一个 session。Session 保存登录 URL 和 AccessToken；每个 profile 分别指定目标阿里云账号和访问配置，并保存各自的 STS 凭证。

#### 共享 session

首次使用时，可以一步完成配置和登录：

```sh
aliyun configure sso login --sso-session company \
  --cloud-sso-sign-in-url 'https://signin-example.alibabacloudsso.com/device/login'
```

请将示例 URL 替换为实际的 CloudSSO 登录入口。命令先保存配置，再打开浏览器完成授权。不传 URL 时，已有 session 直接使用保存的 URL；新 session 会提示输入。授权失败后配置仍会保留，可重新执行登录命令；URL 未变化时，登录失败也不会清除原有 token。

如果只想保存配置、不立即登录，使用：

```sh
aliyun configure sso set --sso-session company \
  --cloud-sso-sign-in-url 'https://signin-example.alibabacloudsso.com/device/login'
```

登录成功后，交互式配置一个 profile，按提示选择账号和访问配置：

```sh
aliyun configure --mode CloudSSO --profile prod-readonly --sso-session company
```

也可以直接指定账号和访问配置，创建另一个引用相同 session 的 profile：

```sh
aliyun configure set --mode CloudSSO --profile test-admin \
  --sso-session company \
  --cloud-sso-account-id '<AccountId>' \
  --cloud-sso-access-config '<AccessConfigurationId>' \
  --region cn-hangzhou
```

请将账号 ID 和访问配置 ID 替换为已授权给当前 CloudSSO 用户的实际值。不同 profile 可以使用不同账号和权限，同时共享一次登录：

```sh
aliyun sts GetCallerIdentity --profile prod-readonly
aliyun sts GetCallerIdentity --profile test-admin
```

共享 session 有效时，CLI 按需获取或刷新各 profile 的 STS 凭证，不重复打开浏览器。Session 过期后，重新登录一次即可供所有引用它的 profile 使用：

```sh
aliyun configure sso login --sso-session company
# 也可以通过 profile 找到它引用的 session 并登录。
aliyun configure sso login --profile prod-readonly
```

重新登录不会清除尚未过期的 STS。不同用户身份应使用不同 session 名称。修改 profile 的 session、账号或访问配置时，会清空该 profile 的旧 STS 凭证。

#### 删除 session

删除不再使用的 session：

```sh
aliyun configure sso delete --sso-session company
```

如果仍有 profile 引用该 session，删除会被拒绝，并列出相关 profile。请先修改这些 profile 的关联，或显式删除不再使用的 profile。

#### 原有的 profile 登录流程

没有配置 `sso_session` 的已有 CloudSSO profile，仍使用原流程：

```sh
aliyun configure --mode CloudSSO --profile cloud-sso
aliyun sts GetCallerIdentity --profile cloud-sso
```

按提示输入登录 URL，在浏览器完成授权，再选择账号和访问配置。登录 URL、AccessToken 和 STS 都保存在该 profile 中。登录过期后，重新执行同一条 `configure` 命令。

已有 profile 不会自动迁移。如需关联共享 session，先登录该 session，再执行：

```sh
aliyun configure --mode CloudSSO --profile cloud-sso --sso-session company
```

原账号和访问配置仍可用时，会继续使用已有选择。保存成功后，profile 改为引用共享 session，不再单独保存 CloudSSO 登录 URL 和 AccessToken。


## 外部凭证源

### 外部程序

`External` 会运行配置的本地命令，并将其输出作为凭证。外部程序需要遵循以下约定：

1. 将凭证响应写入标准输出。
2. 标准输出只能包含一个有效的 JSON 对象；诊断信息应写入标准错误。
3. 返回 `mode` 以及该模式要求的全部凭证字段。目前支持返回 `AK` 和 `StsToken` 两种模式。

AK 返回结构：

```json
{
  "mode": "AK",
  "access_key_id": "<AccessKeyId>",
  "access_key_secret": "<AccessKeySecret>"
}
```

StsToken 返回结构：

```json
{
  "mode": "StsToken",
  "access_key_id": "<AccessKeyId>",
  "access_key_secret": "<AccessKeySecret>",
  "sts_token": "<SecurityToken>"
}
```

交互式配置：

```text
$ aliyun configure --mode External --profile external
Configuring profile 'external' in 'External' authenticate mode...
Process Command []: <credential-command>
Default Region Id []: cn-hangzhou
Default Output Format [json]: json (Only support json)
Default Language [zh|en] zh:
Saving profile[external] ...Done.
```

### Credentials URI

`CredentialsURI` 从本地或远程 HTTP 地址获取临时凭证。交互式配置示例：

```text
$ aliyun configure --profile uri --mode CredentialsURI
Configuring profile 'uri' in 'CredentialsURI' authenticate mode...
Credentials URI []: http://127.0.0.1:6666/credentials
Default Region Id []: cn-hangzhou
Default Output Format [json]: json (Only support json)
Default Language [zh|en] zh:
Saving profile[uri] ...Done.
```

保存后的 Profile 等价于：

```json
{
  "profiles": [
    {
      "name": "uri",
      "mode": "CredentialsURI",
      "credentials_uri": "http://127.0.0.1:6666/credentials"
    }
  ]
}
```

也可以只为当前进程设置 `ALIBABA_CLOUD_CREDENTIALS_URI`，而不把 URI 保存到 Profile。

服务必须返回 HTTP 200，并提供类似以下结构的凭证：

```json
{
  "Code": "Success",
  "AccessKeyId": "STS....",
  "AccessKeySecret": "temporary-secret",
  "SecurityToken": "security-token",
  "Expiration": "2030-01-02T15:04:05Z"
}
```

非 200 响应、响应格式错误或缺少凭证字段时，CLI 会将其视为凭证获取失败。

在受限环境中设置 `ALIBABA_CLOUD_DISABLE_EXTERNAL_PROCESS=true`，可以同时禁止外部进程执行和 CredentialsURI 请求。

## 请求配置

### 请求超时

通过 `aliyun-openapi-runtime` 执行的 OpenAPI（短横线风格）命令在 profile 和命令行都未指定时，使用以下默认网络超时：

| 项目 | 默认值 | 覆盖方式 |
| --- | --- | --- |
| 连接超时 | 5 秒 | `--connect-timeout <秒>` 或 profile 的 `connect_timeout` 字段 |
| 读超时 | 10 秒 | `--read-timeout <秒>` 或 profile 的 `read_timeout` 字段 |

超时按命令行参数、profile、接口元数据超时（存在且为正数时）、内置默认值的顺序解析。元数据超时为 0 或负数时视为未设置，回退到内置默认值。

以上默认值仅适用于 OpenAPI 运行时命令。内置 OSS 命令（`aliyun oss ...`）在 profile 与命令行都未指定时，沿用自身的连接 120 秒 / 读 1200 秒默认值；外部插件命令仅在 profile 设置超时时通过 `ALIBABA_CLOUD_CONNECT_TIMEOUT` / `ALIBABA_CLOUD_READ_TIMEOUT` 继承，否则由插件自身默认值决定。

SSE 流式响应仍使用连接超时，以及仅约束等待响应头的读超时（默认分别为 5 秒和 10 秒）。流式连接不设置整体请求超时，因此即使响应持续超过读超时也会完整接收。接口元数据不会缩短 SSE 的响应头等待时间；显式设置 `--connect-timeout`、`--read-timeout` 或 profile 值时仍会生效。

```sh
aliyun ecs describe-instances --connect-timeout 3 --read-timeout 30
```

### OpenAPI 签名版本

CLI 支持 OpenAPI 签名 V4。可通过 `--cli-sign-version`、Profile 的 `signature_version` 或环境变量 `ALIBABA_CLOUD_SIGNATURE_VERSION` 选择签名版本。

FNF 使用该产品要求的旧版签名。通过 SDK 的 SSE 客户端调用 POP 流式接口时，请使用默认签名。

| 值 | 行为 |
| --- | --- |
| `v4` | 使用签名 V4 |
| 空值 | 清空已配置的签名版本，恢复默认签名 |

其他值会报错不支持。优先级：命令行 flag > Profile > 环境变量 > 默认行为。传入 `--cli-sign-version ''` 会清空并恢复默认，且不会再被环境变量中的 `v4` 补回。

单次命令开启：

```sh
aliyun ecs describe-regions --cli-sign-version v4
```

在 Profile 中设为默认（复用同一 flag）：

```sh
aliyun configure set --profile default --cli-sign-version v4
```

清空 Profile 中的签名版本，恢复默认：

```sh
aliyun configure set --profile default --cli-sign-version ''
```

或仅对当前进程设置 / 清空环境变量：

```sh
export ALIBABA_CLOUD_SIGNATURE_VERSION=v4
export ALIBABA_CLOUD_SIGNATURE_VERSION=
```

未设置时，签名行为与现在一致。

## 环境变量

环境变量可以选择 Profile，或补全命令参数/Profile 中未提供的字段。常用变量包括：

| 环境变量 | 用途 |
| --- | --- |
| `ALIBABA_CLOUD_PROFILE` | 选择 Profile |
| `ALIBABA_CLOUD_IGNORE_PROFILE=TRUE` | 忽略 Profile 文件 |
| `ALIBABA_CLOUD_PROFILE_MODE` | 选择 `Anonymous` 等模式 |
| `ALIBABA_CLOUD_ACCESS_KEY_ID` | AccessKey ID |
| `ALIBABA_CLOUD_ACCESS_KEY_SECRET` | AccessKey Secret |
| `ALIBABA_CLOUD_SECURITY_TOKEN` | STS SecurityToken |
| `ALIBABA_CLOUD_REGION_ID` | 默认地域 |
| `ALIBABA_CLOUD_STS_ENDPOINT` | 覆盖 STS Endpoint |
| `ALIBABA_CLOUD_ENDPOINT` | 覆盖产品 Endpoint |
| `ALIBABA_CLOUD_SIGNATURE_VERSION` | OpenAPI 签名版本：当前仅支持 `v4`；仅在未设置 flag 且 Profile 为空时生效；设为空可清空并恢复默认 |
| `ALIBABA_CLOUD_ENDPOINT_SUFFIX` | 设置 `aliyuncs.alibaba`，将请求地址的 `.aliyuncs.com` 后缀切换为 `.aliyuncs.alibaba` |
| `ALIBABA_CLOUD_CREDENTIALS_URI` | CredentialsURI 地址 |
| `ALIBABA_CLOUD_OIDC_PROVIDER_ARN` | OIDC Provider ARN |
| `ALIBABA_CLOUD_OIDC_TOKEN_FILE` | OIDC Token 文件 |
| `ALIBABA_CLOUD_ROLE_ARN` | RAM 角色 ARN |
| `ALIBABA_CLOUD_BEARER_TOKEN` | Bearer Token |
| `ALIBABA_CLOUD_LANGUAGE` | `en` 或 `zh` 输出语言 |
| `DEBUG=dara` | 打印 SDK HTTP 诊断信息；分享前请检查敏感内容 |

例如，切换 OpenAPI（包括插件命令）、SLS、STS 和内置 OSS 的请求域名：

```bash
export ALIBABA_CLOUD_ENDPOINT_SUFFIX=aliyuncs.alibaba
aliyun ecs DescribeRegions --region cn-hangzhou
```

此设置覆盖 `aliyun` 主程序处理的请求地址，包括扩展工具（如 ossutil）的下载和版本检查、插件包下载、自升级、登录和凭证请求，以及主程序转交给外部工具的 endpoint 参数和环境变量。仅替换主机名末尾的 `.aliyuncs.com`，保留协议、端口、路径和查询参数；其他域名和 IP 地址保持原样。dry-run 显示切换后的地址。未设置、空值或 `aliyuncs.com` 使用原域名；值会去除首尾空白，其他值会报错。使用 `unset ALIBABA_CLOUD_ENDPOINT_SUFFIX` 恢复默认行为。外部工具自行生成的请求地址仍需该工具自身支持此变量。Spark 提交工具使用临时配置传递切换后的 endpoint，避免把环境变量的效果写入持久配置。

命令行参数对当前调用具有更高优先级。不要在共享机器上全局导出敏感凭证。

## 语言与自动补全

使用 `--language en` 或 `--language zh` 可以设置单次命令语言，也可以在 Profile 中保存默认语言。启用 Shell 自动补全：

```sh
aliyun auto-completion
```

使用 `aliyun auto-completion --uninstall` 删除已安装的自动补全。

下一步：[调用 API 和处理输出](./usage.md)。
