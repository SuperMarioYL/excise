[简体中文](./README.zh-CN.md) · [Website](https://excise.lei6393.com) · [GitHub](https://github.com/SuperMarioYL/excise) · [Apache-2.0 License](./LICENSE)

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="./assets/presentation/hero-mobile-dark.svg">
  <source media="(max-width: 600px)" srcset="./assets/presentation/hero-mobile-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="./assets/presentation/hero-dark.svg">
  <img src="./assets/presentation/hero-light.svg" width="960" alt="Hero diagram">
</picture>

# Excise

**Remove selected transcript turns with a visible diff.**

Excise lists and edits supported coding-agent transcripts, preserving stable turn IDs and tool-call relationships while exposing the proposed cut before writing.

## Why use it

A failed detour can consume context while the rest of a session remains useful. Select the specific turns, inspect dependency warnings and retain a snapshot when changing an existing supported transcript.

- **Keep the useful turns** — Select a range instead of discarding the entire session.
- **Inspect before writing** — Dry-run shows the proposed transcript diff.
- **Keep recoverable edits** — Existing write targets get a compressed snapshot, and rollback restores the recorded path from any working directory.

## Architecture

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="./assets/presentation/architecture-mobile-dark.svg">
  <source media="(max-width: 600px)" srcset="./assets/presentation/architecture-mobile-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="./assets/presentation/architecture-dark.svg">
  <img src="./assets/presentation/architecture-light.svg" width="960" alt="Architecture diagram">
</picture>

Format loaders produce a shared turn model. Heuristics rank removal candidates; optional model reranking refines the shortlist. The dependency graph checks selected turns, the TUI or cut command presents a diff, and writers apply changes with snapshot and edit-log support.

| Component | Where it lives | Responsibility |
| --- | --- | --- |
| Transcript loaders | `internal/session` | Parse Claude JSONL and Cursor JSONL/SQLite into one turn model |
| Suggestions + rerank | `internal/suggest`; `internal/llm` | Score heuristics and optionally rerank the shortlist with Ollama or a remote endpoint |
| Dependency graph | `internal/session/dependency.go` | Pull paired tool results and warn about dangling tool references |
| Diff + write | `internal/tui`; `internal/session/writer.go` | Preview the cut and write the edited transcript |
| Snapshots | `internal/safety` | Gzip snapshots, rollback and the edit log |

## Install and quickstart

Use the Go version declared in `go.mod` (Go 1.24). The source installation below makes the included example reproducible.

```bash
git clone https://github.com/SuperMarioYL/excise.git
cd excise
go build ./cmd/excise
```

Python 3 drives a dry-run cut of turn 5 in the included transcript and verifies its SHA256 is unchanged.

```bash
python3 examples/presentation_demo.py
```

## Recorded demo

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="./assets/presentation/process-mobile-dark.svg">
  <source media="(max-width: 600px)" srcset="./assets/presentation/process-mobile-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="./assets/presentation/process-dark.svg">
  <img src="./assets/presentation/process-light.svg" width="960" alt="Process diagram">
</picture>

The cut preview selects the fifth turn and leaves the input file byte-identical.

```text
Will remove 1 turn(s) (including 0 pulled in by tool-call dependency):
  - u-0003  [user] ~6t  Thanks, that is great.
dry-run; no files written
source unchanged: True
```

The complete command and output are recorded in [docs/demo-results.json](./docs/demo-results.json). Inputs and reproduction code are included in the repository.

![Existing terminal recording](./assets/demo.gif)

The existing recording is retained for context; the text example above documents the reproducible scenario.

## Usage

Run these commands from the repository root after installation. Replace paths for your own data.

```bash
go run ./cmd/excise list testdata/claude_session_simple.jsonl
go run ./cmd/excise suggest testdata/claude_session_polluted.jsonl --json
go run ./cmd/excise cut 5 testdata/claude_session_simple.jsonl --dry-run
# Interactive review of your own file:
go run ./cmd/excise pick session.jsonl
```

| Command | Purpose |
| --- | --- |
| `excise list [path]` | Print the turn table; read-only. |
| `excise suggest [path] [--top N] [--min-score S] [--json] [--llm]` | Rank removal candidates; read-only. `--top 0` shows all candidates. |
| `excise cut <range> [path] [--dry-run] [--yes] [--force]` | Remove a 1-based range such as `5-7,9` after the dependency check. |
| `excise pick [path] [--no-suggest] [--llm]` | Review suggestions and cut interactively. |
| `excise rollback --list` / `excise rollback <id> [--to path]` | List snapshots or restore one. |
| `excise ping --llm` | Probe the configured LLM backend without a session; writes nothing. |

## Configuration

- **Tool and session selection** — `--tool auto|claude|cursor`; unknown values and format mismatches fail, and zero-arg discovery follows the selected tool. An explicit `--session` path overrides the positional argument.
- **Cut behaviour** — `cut` uses 1-based ranges such as `5-7,9` and rejects an empty or separator-only range; `--dry-run` prints the diff, `--yes` accepts a real write, and `--force` overrides dependency warnings. A cut aborts if the transcript changed on disk after it was loaded. Claude interior cuts rewrite surviving `parentUuid` links to the nearest surviving ancestor (or `null`). Cursor SQLite cuts accumulate in an existing `.excised.jsonl` sidecar, leave the live database untouched, and preserve malformed bubble rows as marked system placeholders with a warning.
- **Snapshots and rollback** — Snapshots live in `~/.excise` and are pruned across all session directories after 30 days on a later snapshot write. The edit log records the absolute transcript path, so `rollback ID` restores that file from any working directory and skips malformed log lines. `rollback --list` lists IDs; `rollback ID --to path` selects a destination explicitly.
- **LLM configuration** — Optional `excise.toml` is loaded from the project or XDG config. `[llm]` supports `backend`, `model`, `host`, `top_n`, `timeout_sec`, `provider`, `api_key`, `api_key_env` and `base_url`. The default backend is local Ollama; a remote provider is reached only when `backend = "remote"` (in the file or via `--llm-backend`) is set together with a provider and a key. `--llm-provider`, `--llm-model` and `--llm-host` (Ollama) override the file. An explicit `--top N` still bounds the rows printed under `--llm`, and a rerank reply whose turn IDs match no shortlist entry falls back to heuristic ranking.

```toml
[llm]
backend = "ollama"            # default; "remote" opts into a remote provider
host = "http://localhost:11434"
model = "llama3.2"
top_n = 5
timeout_sec = 20
# For backend = "remote":
# provider = "openai"         # openai | anthropic | openrouter
# api_key_env = "OPENAI_API_KEY"
# base_url = "https://api.openai.com"
```

## Integrations and responsibilities

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="./assets/presentation/integrations-mobile-dark.svg">
  <source media="(max-width: 600px)" srcset="./assets/presentation/integrations-mobile-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="./assets/presentation/integrations-dark.svg">
  <img src="./assets/presentation/integrations-light.svg" width="960" alt="Integrations diagram">
</picture>

Choose the input and output route that matches your workflow. The local example below exercises the stated subset.

| Route | Implemented role |
| --- | --- |
| Claude Code JSONL | Read and rewrite supported records |
| Cursor JSONL / SQLite | SQLite writes an excised sidecar and leaves the live database untouched |
| TUI / range CLI | Interactive or explicit selection |
| Ollama / remote API | Opt-in shortlist reranking |
| Gzip snapshots | Rollback for an existing write target |

## Limits and next steps

- The demo is dry-run only and confirms the original bytes stay unchanged. It does not test a running agent reloading the file.
- Cursor SQLite editing writes a .excised.jsonl sidecar rather than changing the live database. The first sidecar has no previous version to restore.
- Model reranking is opt-in and can send transcript excerpts to the configured endpoint. Heuristic suggestions are review candidates, not proof that a turn is useless.

More transcript adapters and broader end-to-end compatibility checks are future directions; retain a representative fixture when reporting a format mismatch.

## License and contributions

Excise is licensed under the Apache License 2.0; see [LICENSE](./LICENSE). When reporting an issue, include a minimal input, the command, and the observed output.
