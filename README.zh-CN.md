[English](./README.md) · [Website](https://excise.lei6393.com) · [GitHub](https://github.com/SuperMarioYL/excise) · [Apache-2.0 许可](./LICENSE)

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="./assets/presentation/hero-mobile-dark.svg">
  <source media="(max-width: 600px)" srcset="./assets/presentation/hero-mobile-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="./assets/presentation/hero-dark.svg">
  <img src="./assets/presentation/hero-light.svg" width="960" alt="Hero diagram">
</picture>

# Excise

**带着可见差异移除选定会话轮次。**

Excise 列出并编辑已支持的编码会话，保留稳定轮次 ID 与工具调用关系，写入前展示待删除内容。

## 为什么需要它

失败的支线可能占用上下文，而其余会话仍然有用。可以选定具体轮次、检查依赖警告，并在修改已有支持格式文件时保留快照。

- **保留有用轮次** — 按范围选择，无需丢弃整个会话。
- **写入前检查** — dry-run 展示待应用的会话差异。
- **保留可恢复编辑** — 修改已有目标前生成压缩快照；rollback 会把快照恢复到记录的文件路径，与执行目录无关。

## 架构

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="./assets/presentation/architecture-mobile-dark.svg">
  <source media="(max-width: 600px)" srcset="./assets/presentation/architecture-mobile-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="./assets/presentation/architecture-dark.svg">
  <img src="./assets/presentation/architecture-light.svg" width="960" alt="Architecture diagram">
</picture>

格式加载器生成共享轮次模型；启发式规则推荐候选，可选模型重排进一步排序。依赖图检查选定轮次，TUI 或 cut 命令展示差异，writer 在快照与编辑日志支持下应用修改。

| 组件 | 位置 | 职责 |
| --- | --- | --- |
| 会话加载器 | `internal/session` | 把 Claude JSONL 与 Cursor JSONL/SQLite 解析为统一的轮次模型 |
| 建议与重排 | `internal/suggest`；`internal/llm` | 运行启发式评分，并可选通过 Ollama 或远程端点重排候选 |
| 依赖图 | `internal/session/dependency.go` | 拉入配对的工具结果，并提示悬空的工具引用 |
| 差异与写入 | `internal/tui`；`internal/session/writer.go` | 预览待删除内容并写入修改后的会话 |
| 快照 | `internal/safety` | gzip 快照、rollback 与编辑日志 |

## 安装与快速上手

使用 `go.mod` 声明的 Go 版本（Go 1.24）。以下源码安装步骤可复现随仓示例。

```bash
git clone https://github.com/SuperMarioYL/excise.git
cd excise
go build ./cmd/excise
```

Python 3 驱动对随仓会话第 5 轮的 dry-run 删除，并核实 SHA256 未变化。

```bash
python3 examples/presentation_demo.py
```

## 实际运行示例

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="./assets/presentation/process-mobile-dark.svg">
  <source media="(max-width: 600px)" srcset="./assets/presentation/process-mobile-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="./assets/presentation/process-dark.svg">
  <img src="./assets/presentation/process-light.svg" width="960" alt="Process diagram">
</picture>

该 cut 预览选中第 5 轮，并保持输入文件逐字节不变。

```text
Will remove 1 turn(s) (including 0 pulled in by tool-call dependency):
  - u-0003  [user] ~6t  Thanks, that is great.
dry-run; no files written
source unchanged: True
```

完整命令与输出保存在 [docs/demo-results.json](./docs/demo-results.json)。输入和复现代码均随仓提供。

![已有终端录制](./assets/demo.gif)

保留已有录制供参考；上方文字示例给出当前可复现的操作。

## 用法

安装后在仓库根目录运行以下命令；处理自己的数据时替换相应路径。

```bash
go run ./cmd/excise list testdata/claude_session_simple.jsonl
go run ./cmd/excise suggest testdata/claude_session_polluted.jsonl --json
go run ./cmd/excise cut 5 testdata/claude_session_simple.jsonl --dry-run
# Interactive review of your own file:
go run ./cmd/excise pick session.jsonl
```

| 命令 | 用途 |
| --- | --- |
| `excise list [path]` | 打印轮次表；只读。 |
| `excise suggest [path] [--top N] [--min-score S] [--json] [--llm]` | 排序待删除候选；只读。`--top 0` 显示全部候选。 |
| `excise cut <range> [path] [--dry-run] [--yes] [--force]` | 检查依赖后移除从 1 开始的范围（如 `5-7,9`）。 |
| `excise pick [path] [--no-suggest] [--llm]` | 交互式检查建议并执行删除。 |
| `excise rollback --list` / `excise rollback <id> [--to path]` | 列出快照或恢复指定快照。 |
| `excise ping --llm` | 无需会话文件即可探测所配 LLM 后端；不写入任何内容。 |

## 配置

- **工具与会话选择** — `--tool auto|claude|cursor`；未知取值与格式不匹配都会报错，零参数自动发现会按所选工具进行。显式 `--session` 路径优先于位置参数。
- **删除行为** — `cut` 使用从 1 开始的 `5-7,9` 等范围，并拒绝空范围或仅含分隔符的范围；`--dry-run` 展示差异，`--yes` 确认真实写入，`--force` 跳过依赖警告。若载入后会话文件在磁盘上发生变化，cut 会中止。Claude 中间轮次删除会把幸存记录的 `parentUuid` 改写为最近的幸存祖先（或 `null`）。Cursor SQLite 的连续删除会累积到已有的 `.excised.jsonl` 旁路文件，不修改在线数据库，并将畸形 bubble 行保留为带警告的系统占位轮次。
- **快照与回滚** — 快照存放在 `~/.excise`，后续写快照时会跨所有会话目录清理超过 30 天的旧项。编辑日志记录会话的绝对路径，因此 `rollback ID` 可从任意工作目录恢复到原文件，并跳过格式损坏的日志行。`rollback --list` 列出 ID；`rollback ID --to path` 显式指定恢复目标。
- **LLM 配置** — 可选的 `excise.toml` 从项目或 XDG 配置目录加载。`[llm]` 支持 `backend`、`model`、`host`、`top_n`、`timeout_sec`、`provider`、`api_key`、`api_key_env` 与 `base_url`。默认后端为本地 Ollama；只有当 `backend = "remote"`（在配置文件或 `--llm-backend` 中设置）同时配有 provider 与密钥时才会调用远程提供方。`--llm-provider`、`--llm-model` 与 `--llm-host`（Ollama）可覆盖配置文件。即使配合 `--llm`，显式 `--top N` 仍限制打印行数；重排回复的 turn_id 与候选列表无一匹配时会回退到启发式排序。

```toml
[llm]
backend = "ollama"            # 默认；设为 "remote" 才启用远程提供方
host = "http://localhost:11434"
model = "llama3.2"
top_n = 5
timeout_sec = 20
# backend = "remote" 时：
# provider = "openai"         # openai | anthropic | openrouter
# api_key_env = "OPENAI_API_KEY"
# base_url = "https://api.openai.com"
```

## 集成与职责分工

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="./assets/presentation/integrations-mobile-dark.svg">
  <source media="(max-width: 600px)" srcset="./assets/presentation/integrations-mobile-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="./assets/presentation/integrations-dark.svg">
  <img src="./assets/presentation/integrations-light.svg" width="960" alt="Integrations diagram">
</picture>

根据工作流选择输入与输出路径。本文本地示例验证其中明确说明的子流程。

| 路径 | 已实现职责 |
| --- | --- |
| Claude Code JSONL | 读取并重写受支持的记录 |
| Cursor JSONL / SQLite | SQLite 写入 excised 旁路文件，不修改在线数据库 |
| TUI / 范围 CLI | 交互式或显式选择 |
| Ollama / 远程 API | 可选候选重排 |
| Gzip 快照 | 为已有写入目标提供回滚 |

## 限制与后续方向

- 示例仅 dry-run，并确认源字节不变；不测试运行中的 Agent 重新加载文件。
- Cursor SQLite 编辑生成 .excised.jsonl 旁路文件，不修改在线数据库；首次生成的旁路文件没有旧版本可恢复。
- 模型重排需主动开启，可能向所配端点发送会话片段。启发式建议只是待检查候选，不证明某轮无用。

后续方向是更多会话适配器与端到端兼容性验证；反馈格式不兼容时应提供有代表性的 fixture。

## 许可与贡献

Excise 采用 Apache License 2.0 许可，详见 [LICENSE](./LICENSE)。反馈问题时请提供最小输入、执行命令和实际输出。
