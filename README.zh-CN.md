# Heimdall

**语言 / Language:** [English](README.md) · [한국어](README.ko.md) · **[简体中文](README.zh-CN.md)** · [日本語](README.ja.md) · [Español](README.es.md)

Heimdall 是面向可信本地 agent harness 的**证据优先、确定性评估器**。它会冻结目标，在一次性副本中执行声明的命令，验证明确的产物，封存内容受限的证据，并将硬门槛归约为四种状态之一。

> **默认文档语言：** 英语。本文件是英文默认 README 的翻译。
>
> **当前状态：** Go MVP，已经提供不可变且经过 checksum 验证的二进制 release。`v0.1.1` 精确对应 `main` commit [`de23765d`](https://github.com/JeremyDev87/heimdall/commit/de23765d85868d87c3a5ba9d45fe2cf8b59b6018)。draft build、远程 byte 比较、无 token runtime、不可变发布门槛均在 [workflow run 47747472582](https://github.com/JeremyDev87/heimdall/actions/runs/47747472582) 中通过。

## 为什么使用 Heimdall

agent 或 harness 输出 `PASS`、`approved`、`read_only` 并不是独立证据。Heimdall 会在生成 verdict 前记录进程退出码、产物 digest、源代码不变性、workspace 边界写入和 policy identity。

权威路径是确定性的。本仓库不包含 LLM grader、数字评分、自动修复器、dashboard、approval service 或 universal adapter。

## 不可变二进制 release

稳定分发渠道是不可变的 [`v0.1.1` release](https://github.com/JeremyDev87/heimdall/releases/tag/v0.1.1)，且只包含以下三个 asset：

- `heimdall_0.1.1_linux_amd64.tar.gz`
- `heimdall_0.1.1_darwin_arm64.tar.gz`
- `checksums.txt`

每个压缩包仅包含 `heimdall`、`LICENSE` 和 `README.md`。包内的 README 是创建 `v0.1.1` 标签时的文档，介绍的是上一版二进制发行版 `v0.1.0`。请参阅默认分支上的 README 获取最新安装说明。

解压前先验证 checksum，再检查 runtime provenance：

```bash
ARCHIVE=heimdall_0.1.1_darwin_arm64.tar.gz
curl -fLO "https://github.com/JeremyDev87/heimdall/releases/download/v0.1.1/${ARCHIVE}"
curl -fLO https://github.com/JeremyDev87/heimdall/releases/download/v0.1.1/checksums.txt
grep "  ${ARCHIVE}\$" checksums.txt | shasum -a 256 --check
tar -xzf "${ARCHIVE}"
./heimdall version
```

Linux amd64 请改为设置 `ARCHIVE=heimdall_0.1.1_linux_amd64.tar.gz`。输出的 version 必须是 `0.1.1`，commit 必须是 `de23765d85868d87c3a5ba9d45fe2cf8b59b6018`，并且必须存在 `build_date`。

workflow 证明 hosted release run 中 draft artifact 与远程上传 asset 的 byte equality。使用不同 Go toolchain 的本地重建不保证 byte-identical；release 的权威是已发布的 checksum。

## Reusable GitHub Action

以下示例使用已发布的标签 `action-v0.1.0`，运行经过验证的 `v0.1.1` 二进制文件。请先将你控制的目标代码检出到 `GITHUB_WORKSPACE`。Action 运行由工作区相对路径指定的清单，无需安装 Go。

在首个统一发行版 `v0.1.2` 发布之前，请使用 `action-v0.1.0`。Marketplace 中的 `v0.1.1` 对应单独发布的二进制版本。在工作流中将该标签用于 Action 时，会运行旧版二进制文件 `v0.1.0`。

`v0.1.2` 发布后，请在 [GitHub Marketplace](https://github.com/marketplace/actions/heimdall-trusted-local-evaluation) 选择该版本或后续已发布的统一标签，也可以固定标签对应提交的完整 SHA。在 GitHub.com 上，统一版 Action 仅在验证不可变二进制发行版、向 GitHub API 查询元数据时使用作业自动获取的 `GITHUB_TOKEN`。使用统一发行版的自托管运行器须安装 `jq`。

```yaml
- name: Evaluate trusted-local harness
  id: heimdall
  uses: JeremyDev87/heimdall@action-v0.1.0
  with:
    manifest: .heimdall-eval.yaml
```

唯一的 input 是 `manifest`，默认值为 `.heimdall-eval.yaml`。它必须是 workspace-relative POSIX path，并解析为 `GITHUB_WORKSPACE` 内非 symlink 的 regular file。支持的 runner tuple 仅为 `Linux/X64` 和 `macOS/ARM64`。

Action 保留 Heimdall verdict 语义：`PASS=0`、`FAIL=1`、`BLOCKED=2`、`INCONCLUSIVE=3`。Action setup、download、provenance、path 或 artifact validation 失败会输出 `ACTION_ERROR` 并以 `125` 退出；若 binary 意外返回 `0..3` 之外的 exit code，则输出 `ACTION_ERROR` 并保留该 exit code。默认情况下，所有非 PASS 结果都会使 step 失败。若 workflow 需要检查每个 verdict，请只让 Action step 继续，并显式强制最终结果：

```yaml
- name: Evaluate and expose every verdict
  id: heimdall
  continue-on-error: true
  uses: JeremyDev87/heimdall@action-v0.1.0
  with:
    manifest: .heimdall-eval.yaml
- name: Enforce Heimdall verdict
  if: always()
  env:
    HEIMDALL_STATE: ${{ steps.heimdall.outputs.state }}
    HEIMDALL_EXIT: ${{ steps.heimdall.outputs['exit-code'] }}
  run: test "$HEIMDALL_STATE" = PASS && test "$HEIMDALL_EXIT" = 0
```

Output 包括 `state`、`exit-code`、`artifacts-dir`、`evidence-digest`、`report-digest`、`binary-path`、`binary-version` 和 `binary-commit`。Artifact publication 完成后，`artifacts-dir` 是包含 `evidence.json`、`report.json` 与 `report.md` 的 runner 临时目录；`evidence-digest` 是 `evidence.json` 顶层的 `semantic_digest`，`report-digest` 是 `report.json` 顶层的 `semantic_digest`。Publication 前的 early `BLOCKED` 结果可能使该目录为空或不完整，两个 digest output 也可能为空。Runner-local path 不是持久存储；完成 publication 后，machine verdict 的权威来源是 `report.json`。`continue-on-error` 仅用于观察，不能把非 PASS verdict 转换为 acceptance。

此路径仍是 `trusted-local` execution，而不是 sandbox。Action 不会阻止 network 或任意 host write，也不会批准 finding、deploy 或执行外部状态转换。它只能用于 owner-controlled target。

## 从源码构建

要求：Go 1.26 或更高版本。Heimdall 本身没有 Python 或 `uv` runtime dependency，但 target command 可能需要 manifest 声明的 interpreter。

```bash
VERSION=dev
COMMIT="$(git rev-parse HEAD)"
if [ -n "$(git status --porcelain=v1 --untracked-files=normal --ignore-submodules=dirty)" ]; then
  COMMIT="${COMMIT}-dirty"
fi
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
go build -trimpath \
  -ldflags="-X github.com/JeremyDev87/heimdall/internal/cli.Version=${VERSION} -X github.com/JeremyDev87/heimdall/internal/cli.Commit=${COMMIT} -X github.com/JeremyDev87/heimdall/internal/cli.BuildDate=${BUILD_DATE}" \
  -o ./bin/heimdall ./cmd/heimdall
./bin/heimdall version
./bin/heimdall validate fixtures/pass/eval.yaml
./bin/heimdall evaluate fixtures/pass/eval.yaml --out /tmp/heimdall-pass
```

对于新的 owner-controlled command harness，可以初始化 fail-closed scaffold：

```bash
/path/to/heimdall init --preset command-artifact --target . -- ./scripts/verify-harness.sh
/path/to/heimdall check
```

`init` 不会从第一次运行中学习预期证据，也不会覆盖不同的 scaffold。提供的 command 必须自行验证 harness 结果；只返回成功 exit 的 command 不是 artifact oracle。

## MVP 架构

```text
versioned eval manifest + policy
              │
              ▼
frozen target → trusted-local runner → deterministic checks
              │
              ▼
content-light evidence → hard-gate reducer → JSON + Markdown report
```

Manifest 声明相对 target root、版本化 policy、argv-only command、timeout 和确定性的文件检查：

```yaml
schema_version: "1.0"
target:
  id: example-harness
  root: target
policy:
  id: harness-readiness
  version: "1"
  path: ../../policies/harness-readiness-v1.yaml
isolation: trusted-local
command:
  argv: [python3, run.py]
  timeout_seconds: 10
checks:
  - id: result
    kind: file_equals
    path: result.txt
    expected: "ok\n"
```

支持的 check 类型是 `file_exists`、`file_equals` 和 `path_absent`。未知字段、重复 YAML key、path traversal、policy drift 和 malformed contract 都会 fail closed。

## 状态和退出码

| 状态 | Exit | 含义 |
| --- | ---: | --- |
| `PASS` | 0 | 所有必需的确定性门槛通过 |
| `FAIL` | 1 | verifier、command、no-write 或 workspace 边界门槛失败 |
| `BLOCKED` | 2 | contract、policy、target 或执行前提不可用 |
| `INCONCLUSIVE` | 3 | 执行不完整或缺少必需证据 |

Hard failure 不能通过平均被抵消。这个确定性 MVP 不让模型猜测 `failure_honesty`，因此保持为 `N/A`。

## Evidence contract

一次评估只写入三个产物：

- `evidence.json`：target/policy digest、process receipt、content digest、check receipt；
- `report.json`：canonical state、reason code、criteria、semantic digest；
- `report.md`：`report.json` 的确定性投影。

Raw stdout、stderr、environment value、target content、credential 和绝对 target path 不会复制到报告中，只以 content digest 和 byte size 表示。semantic document 不含 timestamp 和临时路径，因此可比较重复运行。

## 安全与平台边界

`trusted-local` 表示 target 是 owner-controlled code。在支持的 hosted runtime 中，Heimdall 使用 temporary copy、argv-only subprocess、reduced environment、process-group timeout cleanup 和 source no-write verification。

**这不是 OS sandbox：** 它不会阻止 network access 或任意 host write。不要使用此 runner 评估 adversarial 或 third-party code；这类 target 需要未来的 container 或 host-enforced sandbox backend。最终 acceptance 和每一次外部状态转换都由人或 host 控制。

Cross-build 成功与 hosted runtime 证据是两类不同证据。随附的 Hermes Skill 可分发，但不会自动安装。

## Real-target validation

第一次 trusted-local pilot 使用 Heimdall `27c0aa105d7216bdc8d67ee3f544e3459422d7d0` 评估 `ddalggak` `89868c05ca781365701362db08666bca503901b2`。两次 clean positive evaluation 得到相同的 evidence digest `d172d008de8152b7219c3f3b661219f1c3d265015936cc34ae5b069907cd1c98` 和 report digest `969e6a8e589bec08aee40ffdf0ee71b67677e37796026fb3092a702f8618c15b`，target no-write 为 true。fixture-tamper probe 以 exit `1` 结束，并归约为 `FAIL`，原因是 `command_failed` 和 `required_evidence_missing`。

Hosted Linux real-target lane 使用精确的 Heimdall revision 和固定的 `ddalggak` revision，验证 manifest、执行两次评估，并要求 `PASS`、receipt 通过、semantic digest 重复、target 未改变以及 `outside_workspace_write=false`。该受限 receipt 不会观察任意 host write，也不会把 `trusted-local` 变成 OS sandbox。复现命令：

```bash
bash scripts/verify-ddalggak-real-target.sh \
  /path/to/ddalggak /tmp/heimdall-ddalggak-real-target \
  89868c05ca781365701362db08666bca503901b2 "$(git rev-parse HEAD)"
```

## 验证与 regression corpus

固定 corpus 覆盖有证据的 PASS、缺少证据但看似 PASS 的自报、missing receipt、disposable target 外写入，以及被当作数据处理的 injection-like text。Go tests 还覆盖 source mutation、non-zero exit、timeout descendant cleanup、schema closure、output containment、duplicate key、symlink rejection 和 credential redaction。

```bash
test -z "$(gofmt -l .)"
go vet ./...
go test ./... -count=1
go test -race ./... -count=1
go build -trimpath -o /tmp/heimdall ./cmd/heimdall
```

## Repository layout

```text
cmd/heimdall/        CLI entrypoint
internal/            contract、runner、reducer、report 和确定性工具
schemas/             strict v1 input/evidence/report contract
policies/            版本化 policy artifact
fixtures/            固定的 adversarial/benign corpus
testdata/oracle/     冻结的跨语言 parity receipt
skill/heimdall/      可分发 Hermes Skill；不会自动安装到 profile
templates/           embedded onboarding scaffold template
```

## License 与分发边界

Heimdall source code 使用 [MIT License](LICENSE)。不可变的 `v0.1.1` binary release 是单独的、经过 checksum 验证的 distribution artifact。不要混淆 source reuse、binary redistribution 和 stable installation channel 的声明。

## 后续工作

Reusable GitHub Action 现在会消费已验证的 immutable release contract。Container isolation、automatic approval、deployment 和 numeric scoring 仍不在本 MVP 范围内。
