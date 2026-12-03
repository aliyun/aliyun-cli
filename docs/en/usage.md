# Commands, output, and automation

[Documentation index](../README.md) | [简体中文](../zh-CN/usage.md)

## Command forms

For RPC APIs, use either the traditional PascalCase operation name or the kebab-case command name:

```sh
aliyun <product> <Operation> [--Parameter value ...]
aliyun <product> <operation-name> [--parameter value ...]

aliyun ecs DescribeInstances --RegionId cn-hangzhou
aliyun ecs describe-instances --biz-region-id cn-hangzhou
```

The two command forms call the same API; only the operation and parameter spelling differs. For example:

```sh
# List regions
aliyun ecs DescribeRegions
aliyun ecs describe-regions

# List instances
aliyun ecs DescribeInstances --RegionId cn-hangzhou --PageSize 10
aliyun ecs describe-instances --biz-region-id cn-hangzhou --page-size 10

# Show one instance
aliyun ecs DescribeInstanceAttribute --InstanceId i-1234567890abcdef
aliyun ecs describe-instance-attribute --instance-id i-1234567890abcdef
```

In practice:

- PascalCase commands use the original API operation name, such as `DescribeInstances`, and usually keep the original API parameter names such as `--RegionId` and `--InstanceId`.
- Kebab-case commands use the metadata-derived command name, and parameter names are also exposed in kebab-case where defined by metadata. Use the local command help for the exact flag names. For example, `describe-instances` uses `--biz-region-id`, while `describe-instance-attribute` uses `--instance-id`.

The subcommand casing decides which engine handles the call: an all-lowercase subcommand is routed to the plugin/runtime engine, while a subcommand containing uppercase letters goes through the built-in OpenAPI path. Do not mix the two spellings in one command — `aliyun ecs DescribeInstances --biz-region-id cn-hangzhou` fails with an unknown parameter error; pair `--RegionId` with `DescribeInstances` and `--biz-region-id` with `describe-instances`.

Product-level help follows the same split. Without an installed product plugin, `aliyun ecs --help` shows the PascalCase command list by default; products that exist only in the bundled metadata show the kebab-case list. One-shot environment variables can switch the product Help style. The forms below affect only that invocation and do not persist in the shell:

```sh
# Switch from traditional PascalCase Help to kebab-case Help
ALIBABA_CLOUD_BASELINE_PRODUCT_HELP=true aliyun ecs --help

# Return to traditional PascalCase Help
ALIBABA_CLOUD_BASELINE_PRODUCT_HELP=false aliyun ecs --help

# Switch from installed plugin Help to traditional PascalCase Help
ALIBABA_CLOUD_ORIGINAL_PRODUCT_HELP=true aliyun ecs --help

# Return to installed plugin Help
ALIBABA_CLOUD_ORIGINAL_PRODUCT_HELP=false aliyun ecs --help
```

Style-switch hints appear only in human-readable product-level Help. AI mode uses structured Help to identify the active command style, and API-level Help shows only the parameters for the selected command style.

Use the product/operation forms above for normal API calls. For APIs that can only be addressed by a raw method and path, the CLI retains the following RESTful compatibility form; it is not the recommended form for general use:

```sh
aliyun cs GET /clusters
aliyun cs POST /clusters --body "$(cat input.json)"
aliyun cs DELETE /clusters/<cluster-id>
```

Each API supports one API style. Check its OpenAPI documentation or local CLI help when unsure.

## Discover commands and parameters

Human-readable help:

```sh
aliyun --help
aliyun ecs DescribeInstances --help
aliyun ecs describe-instances --help
```

## Endpoints and unsupported metadata

Product JSON Help exposes `product.endpoints` entries with `regionId` (when regional) and `endpoint`. Query them locally with `aliyun ecs --help --cli-output json --cli-query product.endpoints`; add `--endpoint-type vpc` for VPC endpoint selection.

The CLI normally resolves API versions and endpoints from metadata. To call an API not present in the bundled metadata, use `--force` together with an explicit version and endpoint:

```sh
aliyun newproduct SomeAction \
  --version 2025-01-01 \
  --endpoint newproduct.aliyuncs.com \
  --SomeParameter value \
  --force
```

If the request uses an API or parameter that is not present in the local metadata, the CLI returns `unknown api` or `unknown parameter`. Use `--force` to skip those local checks and continue the call.

`--force` skips API and parameter metadata checks; it does not bypass server-side authorization or validation.

When `--force` is used, these options should normally be provided explicitly:

- `--version`: the API version. Get the version from the product API documentation. For example, ECS commonly uses `2014-05-26`.
- `--endpoint`: the product endpoint. Use the endpoint documented for that product.

Use `--header X-foo=bar` repeatedly to add custom HTTP headers. Use `--secure` to force HTTPS. `--skip-secure-verify` disables certificate verification and is not recommended.

## Fill parameters from a JSON file

`--cli-input-json` supplies product API parameters from a single JSON object instead of a long command line. Keys use the parameter spelling of the command style you call: PascalCase for traditional commands, kebab-case for kebab-case and installed-plugin commands.

```sh
cat > create-deployment-set.json <<'EOF'
{
  "RegionId": "cn-hangzhou",
  "DeploymentSetName": "Default",
  "Description": "My default deployment set.",
  "Domain": "Default",
  "Granularity": "Host",
  "Strategy": "LooseDispersion"
}
EOF

aliyun ecs CreateDeploymentSet --cli-input-json create-deployment-set.json
aliyun ecs CreateDeploymentSet --cli-input-json create-deployment-set.json --DeploymentSetName demo
```

The same API on the kebab-case route takes kebab-case keys. Its own region parameter is spelled as `--help` shows (for this API `biz-region-id`), while `--region` selects the endpoint/signing region:

```sh
cat > create-deployment-set-kebab.json <<'EOF'
{
  "biz-region-id": "cn-hangzhou",
  "deployment-set-name": "Default",
  "description": "My default deployment set.",
  "domain": "Default",
  "granularity": "Host",
  "strategy": "LooseDispersion"
}
EOF

aliyun ecs create-deployment-set --region cn-hangzhou --cli-input-json create-deployment-set-kebab.json
```

Rules:

- Keys must match the parameter names shown by `aliyun <product> <Api> --help` and are case-sensitive. A key starts with a letter or digit and may only contain letters, digits, `-`, `_`, and `.`; use the full name for nested parameters such as `Tag.1.Key`.
- Values must be strings, numbers, or booleans. Pass `null`, arrays, or objects on the command line; RESTful HTTP bodies can use `--body-file`.
- Explicit command line parameters override file values regardless of argument order. A parameter cannot be passed twice.
- `RegionId` is a legacy-only key. On traditional PascalCase commands it behaves like `--RegionId` and also selects the request region; an explicit `--RegionId` or `--region` on the command line wins. Kebab-case and plugin commands reject a `RegionId` key: pass the API's own region parameter under its kebab-case name (for example `biz-region-id`) and use `--region` for the endpoint/signing region.
- Kebab-case and plugin commands also reject names reserved by the engine (for example `--pager`/`--all-pages`, `--no-stream`, `--waiter`, and `--output`), so a file value is never expanded into a global option; pass such options on the command line.
- A missing file, invalid JSON, a non-object root, a key ending in `-FILE`, an invalid key name, or a key that collides with a global flag exits non-zero; the error names the file and parameter but never echoes file contents.
- Only product API commands accept the flag. Local commands such as `configure`, `help`, and `version` reject it.
- The override and validation rules are the same on traditional PascalCase, kebab-case, and installed-plugin commands; only the parameter spelling follows the command style. The plugin or engine never receives `--cli-input-json` itself, even when the file contributes no parameters.

## Validate without invoking

Use `--cli-dry-run` before a mutating call:

```sh
aliyun ecs run-instances ... --cli-dry-run
```

Support depends on the API metadata. CLI dry-run validation is not a substitute for reviewing permissions and resource impact.

## Filter and format output

### Table output

OpenAPI responses are JSON by default. For example, a `DescribeInstances` response may contain a collection like this:

```json
{
  "PageNumber": 1,
  "TotalCount": 2,
  "PageSize": 10,
  "RequestId": "2B76ECBD-A296-407E-BE17-7E668A609DDA",
  "Instances": {
    "Instance": [
      {
        "InstanceId": "i-12345678912345678123",
        "Status": "Stopped"
      },
      {
        "InstanceId": "i-abcdefghijklmnopqrst",
        "Status": "Running"
      }
    ]
  }
}
```

Use `--output` to select the collection and render selected fields as a table:

```sh
aliyun ecs DescribeInstances \
  --output cols=InstanceId,Status rows=Instances.Instance[]
```

The result is:

```text
InstanceId                    | Status
----------                    | ------
i-12345678912345678123        | Stopped
i-abcdefghijklmnopqrst        | Running
```

`--output` supports the following fields:

- `cols` is required. It is a comma-separated list of fields evaluated relative to each row. The field names are also used as the table headers.
- `rows` is optional. It is a JMESPath expression that selects the array used as table rows. For nested API responses, it is normally required.
- `num=true` is optional and adds a zero-based `Num` column.

For example:

```sh
aliyun ecs DescribeInstances \
  --output cols=InstanceId,Status rows=Instances.Instance[] num=true
```

The `rows` expression must resolve to an array. A missing `cols` value, an invalid JMESPath expression, or a non-array row result causes the command to fail instead of silently producing an incomplete table.

### JMESPath query

Use `--cli-query` to filter or reshape JSON output:

```sh
aliyun ecs describe-instances \
  --cli-query 'Instances.Instance[].{Id:InstanceId,Status:Status}'
```

Use `--quiet` to suppress normal output where supported.

## Pagination

For pageable APIs, `--pager` repeatedly calls the API and merges the collection from every response:

```sh
aliyun ecs describe-instances --pager
```

With no additional fields, the CLI uses the common response fields `PageNumber`, `PageSize`, `TotalCount`, and `NextToken`, and attempts to recognize a nested result array automatically. If the collection cannot be recognized, specify its JMESPath explicitly:

```sh
aliyun ecs DescribeInstances \
  --pager path='Instances.Instance[]'
```

APIs that use non-standard pagination fields can override the mapping:

```sh
aliyun <product> <operation> \
  --pager \
  path='Data.Items[]' \
  PageNumber='PageInfo.PageNumber' \
  PageSize='PageInfo.PageSize' \
  TotalCount='PageInfo.TotalCount'
```

Token-based APIs can specify the token field in the same way:

```sh
aliyun <product> <operation> \
  --pager path='Data.Items[]' NextToken='Data.NextToken'
```

The pager fields are:

| Field | Purpose |
| --- | --- |
| `path` | JMESPath expression selecting the result array to merge |
| `PageNumber` | Page-number request field and response expression |
| `PageSize` | Page-size request field and response expression |
| `TotalCount` | Response expression for the total item count |
| `NextToken` | Next-token request field and response expression |

The final JSON contains the merged collection under `path`; per-page metadata such as request IDs and page numbers is not preserved. Pagination can issue many requests and retain all merged items in memory, so use it carefully for very large result sets. It cannot be combined with `--waiter` or `--cli-dry-run`.

## Wait for a state

`--waiter` repeatedly invokes the same API until a JMESPath expression in the response equals the target value. A typical use case is waiting for an ECS instance to enter the `Running` state after creation:

```sh
aliyun ecs DescribeInstances \
  --InstanceIds '["i-12345678912345678123"]' \
  --waiter expr='Instances.Instance[0].Status' to=Running
```

When the expression matches, the CLI stops polling and prints the final API response. The supported fields are:

- `expr` is required. It is the JMESPath expression evaluated against each response.
- `to` is required. It is the expected value, compared with the evaluated result as text.
- `timeout` is optional. It defaults to 180 seconds; use a value from 1 to 600 seconds for compatibility across command forms.
- `interval` is optional. It defaults to 5 seconds; use a value from 2 to 10 seconds for compatibility across command forms.

To override the polling limits:

```sh
aliyun ecs DescribeInstances \
  --InstanceIds '["i-12345678912345678123"]' \
  --waiter \
  expr='Instances.Instance[0].Status' \
  to=Running \
  interval=5 \
  timeout=300
```

The waiter stops immediately if the API call or JMESPath evaluation fails. If the timeout is reached, the error includes the expression, expected value, and last observed value. `--waiter` cannot be combined with `--pager` or `--cli-dry-run`.

## Price estimates

Add `--estimate-cost` to an OpenAPI command to request a quote from the pricing service:

```sh
aliyun ecs CreateDisk --RegionId cn-hangzhou --ZoneId cn-hangzhou-i \
  --DiskCategory cloud_essd --Size 40 --estimate-cost
```

The CLI requests response version 2 and preserves the server's `success`, `code`, `message`, and `requestId` fields. The service returns `price` when a quote is available and omits it otherwise. The CLI does not synthesize missing fields and also accepts an explicit `price: null` from the service.

| Outcome | success | code | price | Exit code |
| --- | --- | --- | --- | --- |
| Quote obtained | true | Success | Quote object | 0 |
| Confirmed cost-irrelevant | true | PricingNotRequired | Omitted | 0 |
| Quote unavailable | false | PricingNotSupported | Omitted | 3 |

Business outcomes are written to stdout without a second error document on stderr. `--cli-query`, table output, and `--quiet` affect presentation only: exit status is determined from the unfiltered response's top-level `success`. The CLI sends the language selected by `--language`, the profile, or the system locale to the service.

During rolling upgrades, the CLI also accepts legacy quote and business-error JSON, preserving the original fields and RequestId. Authentication, parameter validation, and network errors retain their usual error handling.

## Safety and non-interactive use

Potentially destructive operations may be subject to CLI safety policy and confirmation. Manage policy with:

```sh
aliyun configure safety-policy --help
```

`--yes` skips a confirmation prompt for non-interactive use, but does not override a deny policy. Review the exact command and scope before using it in automation.

Safety policy is disabled by default, and `confirm` is a local CLI confirmation rather than cloud authorization or approval. Use `show` or `list` to inspect the effective policy. When `ALIBABA_CLOUD_SAFETY_POLICY_ENABLED` or `ALIBABA_CLOUD_SAFETY_POLICY_RULES` is set, the displayed policy includes those environment overrides. The CLI refuses to continue when the policy file or environment rules cannot be fully parsed.

After saving an exact rule, the CLI uses the bundled default API version metadata to identify an alternative command name. If the first matching rule in the configuration file does not apply the same action to that name, the CLI prints the name to stderr. Wildcards, REST paths, plugin command hierarchies, and names that cannot be resolved unambiguously do not trigger a notice. This notice does not add rules or change their matching order.

### Command matching rules

Safety policy matches the command name supplied by the caller. It does not automatically match alternative names for the same API. Matching is case-insensitive and supports `*` for any sequence of characters. It does not expand API aliases or convert between PascalCase and kebab-case. For example, `ecs:DeleteInstance` matches `ECS:deleteinstance`, but does not match `ecs:delete-instance`, even though both command forms invoke the same API. This behavior also applies in AI mode.

Configure each spelling used by your scripts or agents:

```sh
aliyun configure safety-policy add --pattern 'ecs:DeleteInstance' --action deny
aliyun configure safety-policy add --pattern 'ecs:delete-instance' --action deny
aliyun configure safety-policy enable
```

Rules are evaluated in order: the first match wins, and unmatched commands are allowed. A wildcard such as `ecs:Delete*` can cover both spellings by their shared prefix, but does not identify every API with a destructive effect. REST method/path commands use `product:METHOD/path` (for example, `cs:DELETE/clusters`); use `cs:DELETE/*` to match slash-prefixed DELETE paths. Plugin subcommand hierarchies use `:` (for example, `fc:function:create`). Configure API-name, method/path, and plugin forms separately when needed. Cloud authorization remains enforced by the service and RAM permissions.

Rule actions are `allow`, `deny`, and `confirm`; `confirm` asks for local confirmation before the command runs. To create an exception for a specific command inside a broader restriction, add an `allow` rule before the broader rule:

```sh
aliyun configure safety-policy add --pattern 'ecs:DescribeInstances' --action allow
aliyun configure safety-policy add --pattern 'ecs:*' --action deny
```

Order still decides the outcome: `add` appends new rules to the end of the list and keeps an updated pattern in its original position. If a broad rule already exists, add the precise `allow` rule before it, or move the broad rule behind the exception with `remove` and `add`.

Built-in extensions (such as `saectl`, `ossutil`, `acrutil`, and `spark-submit`) also check policy before dispatch, ahead of extension installation, credential resolution, and execution. Their identifiers join positional arguments with `:`, for example `saectl:restore` or `acrutil:diagnosis:restore`; `*restore*` matches both. Host configuration options are excluded. Non-option tokens following unknown extension options are retained, so use wildcards when a rule needs to cover additional arguments. Invocations without extension arguments and standalone `help`/`--help`/`-h` or `version`/`--version` requests are exempt. Other invocations are checked even if they contain `--help`, so an option value cannot accidentally bypass policy as a help request.

## Agent-aware optimization and AI mode

AI mode can be managed globally or per command:

```sh
aliyun configure ai-mode --help
aliyun ecs describe-instances --cli-ai-mode
```

When a supported agent environment is detected, in-process OpenAPI commands automatically enable agent-oriented interaction and execution optimizations. These optimizations currently include stricter metadata-based validation and more structured error output, but the exact behavior may change and is not a stable compatibility contract.

`ALIBABA_CLOUD_CLI_AGENT_INTEGRATION` controls automatic Agent integration: unset enables the defaults, `disabled` disables all integrations, `all` enables all, and a comma-separated list such as `ai-mode` enables only named integrations. This does not enable safety policy. Detected Agent identities also add a fixed `Agent/<name>` User-Agent segment independently of the AI-mode integration switch.

Requests made through this automatically enabled mode append the following generic User-Agent marker:

```text
AlibabaCloud-AIMode/enabled
```

To disable automatic agent mode for one command, use `--no-cli-ai-mode`:

```sh
aliyun ecs describe-instances --no-cli-ai-mode
```

See [MCP proxy, OpenTelemetry, and machine-readable interfaces](./integrations.md) for the JSON Help contract, Agent error envelope, exit statuses, trace-context propagation, and MCP proxy security behavior.

## PascalCase argument edge case

This rule applies only to the traditional PascalCase command form. When a parameter value begins with `-`, use `--name=value` so the value is not parsed as another flag:

```sh
aliyun ecs SomeOperation --PortRange=-1/-1
```

## Built-in OSS

See the [built-in OSS automation guide](./oss.md) for JSON/JSONL listing, read-only plans, confirmation, and failure reports.

Next: [manage product plugins](./plugins.md).
