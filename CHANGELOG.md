# Changelog

All notable changes to **Excise** are documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.12.0] — 2026-12-19

### Fixed
- **Interior Claude cuts rewrite `parentUuid` past removed turns.** Surviving
  records whose parent was excised now link to the nearest surviving ancestor
  (or `null`), updating only that field; leaf cuts stay byte-identical. New
  test `internal/session/claude_parent_uuid_test.go`.
- **Repeated Cursor SQLite cuts accumulate in the existing sidecar.** Loading
  a `state.vscdb` with `<db>.excised.jsonl` present reads the edited sidecar
  instead of rebuilding from the live database, so a second cut no longer
  restores the first cut's removals. Sidecar writes unwrap a stored envelope
  before re-enveloping, so repeated cuts keep each row single-enveloped and
  readable. The live database stays untouched and the edit log records each
  delta. New tests
  `internal/session/cursor_recut_test.go` and `cmd/excise/commit_closure_test.go`.
- **Commits abort when the transcript changed on disk after load.** The loader
  records the write target's size/mtime/inode; `commitExcise` re-stats before
  snapshotting, rewriting, or logging. New test
  `cmd/excise/stale_session_test.go`.
- **Malformed edit-log lines no longer hide later rollback entries.**
  `lookupSourcePath` scans line by line and skips undecodable lines, so a
  corrupt prefix cannot break bare `excise rollback <id>`. New test
  `internal/safety/editlog_lookup_test.go`.
- **Previews truncate by rune count, not UTF-8 bytes.** 60 CJK characters now
  stay intact like 60 ASCII characters, and 130-rune inputs cap at 117 runes
  plus `...`. New test `internal/session/preview_text_test.go`.
- **Turn IDs in cut previews and dependency warnings truncate on rune
  boundaries**, so non-ASCII ids never produce invalid UTF-8. Tests in
  `internal/tui/model_test.go`.
- **Expired snapshots are pruned across all session directories** on
  `BeforeWrite`, while fresh snapshots, non-snapshot files, and files outside
  the snapshots root are untouched. New test
  `internal/safety/prune_retention_test.go`.
- **Rerank replies whose `turn_id`s match nothing in the shortlist now fail as
  `ErrLLMUnavailable`**, triggering the documented heuristic fallback instead
  of reporting `UsedLLM=true`. Applies to both Ollama and remote rerankers.
  New test `internal/llm/rerank_unmatched_test.go`.
- **Malformed Cursor SQLite bubbles are preserved as marked system
  placeholders with a stderr warning** instead of being silently dropped from
  listings and sidecars. New test
  `internal/session/cursor_malformed_test.go`.
- **`--tool` is validated and zero-arg discovery is tool-aware.** Unknown
  values error, `--tool cursor` discovers `state.vscdb`, and forced loaders
  reject format mismatches such as a Claude JSONL under `--tool cursor`. New
  test `cmd/excise/tool_flag_test.go`.
- **Empty or separator-only cut ranges are rejected before commit** (`cut ","`
  and `cut ""` no longer create snapshots or log phantom edits). New test
  `cmd/excise/cut_empty_range_test.go`.

## [0.11.0] — 2026-11-16

### Fixed
- **`--session` now overrides the positional path, as its help text always
  promised.** Every subcommand's run function copied the positional argument
  over the value cobra had already parsed from `--session`, so
  `excise list --session A B` listed B and silently ignored the explicit
  flag. The flag now wins; the positional form is only consulted when the
  flag is absent, and `cut` resolves its path argument the same way. New test
  `cmd/excise/session_flag_test.go` drives the real command tree.
- **Rollback restores the transcript whose snapshot it recorded, from any
  working directory.** The edit log stored `source_path` exactly as typed, so
  a cut invoked with a relative path logged `s.jsonl`; `excise rollback <id>`
  run from another directory then wrote a stray `./s.jsonl`, printed
  "restored", and exited 0 while the real transcript stayed cut. `commitExcise`
  now records the absolute write target, so rollback no longer depends on the
  directory it is invoked from. New test
  `cmd/excise/relative_source_path_test.go` performs a relative-path cut and a
  rollback from a sibling directory.
- **An explicit `--top N` still bounds the rows printed under `--llm`.**
  `[llm].top_n` deliberately widens the candidate set sent to the reranker
  (`max(--top, top_n)`), but that same wider list was returned and rendered,
  so `--top 2` with `top_n = 10` printed ten candidates — on the rerank and
  on the LLM-unavailable fallback path. The model still receives the wide
  shortlist; the returned/printed list now honors the documented `--top`
  bound (`--top 0` stays unbounded). Extended
  `cmd/excise/llm_pipeline_test.go`.

## [0.10.0] — 2026-10-14

### Fixed
- **Cursor sessions no longer load scrambled when bubbles carry no
  timestamp.** `SortByTimestamp` (internal/session/loader.go) tie-broke equal
  timestamps with a lexicographic `ID < ID` comparison and ordered zero
  timestamps first — but real Cursor bubbles carry no `timestamp` field at all
  (verified against a live `state.vscdb`: sampled `cursorDiskKV` bubble values
  have `bubbleId`/`type`/`text`/`toolResults` keys and no timestamp), so every
  real Cursor turn loaded with a zero timestamp and the whole conversation was
  re-sorted into random UUID order before the TUI, `cut` indexes, or the
  sidecar write ever saw it. The same root cause moved Claude's preserved
  verbatim rows (mid-file unparseable lines, no-uuid noise rows — both zero
  timestamp) to the TOP of the file on write-back, violating invariant 3.
  `SortByTimestamp` now keeps zero-timestamp turns at their load position and
  no longer tie-breaks equal timestamps by UUID; only genuinely timestamped
  pairs are reordered. New tests `internal/session/session_order_test.go` pin
  insertion order for a timestamp-less Cursor fixture, in-place preservation
  of a mid-file corrupt Claude line through load → excise → write, and that
  timestamped sessions still sort by time.
- **Atomic writes no longer silently reset the transcript's file mode to
  0600.** Every write path (ClaudeWriter, CursorWriter jsonl + sidecar,
  `excise rollback`) replaced the destination via `os.CreateTemp` (mode 0600)
  + rename without restoring permission bits — a 0644 session became
  `-rw-------` after a single cut (verified repro). All four paths now chmod
  the temp file to the destination's existing mode before the rename
  (0644 fallback for a first-time write), and a chmod failure aborts the
  write instead of silently degrading. New tests
  `internal/session/atomic_mode_test.go` and
  `internal/safety/rollback_mode_test.go`.
- **`DefaultCursorPath` honours the documented Windows location.** The
  package doc promises `%APPDATA%/Cursor/...` on Windows and goreleaser ships
  windows binaries, but the candidates list only probed macOS and Linux — so
  zero-arg Cursor discovery always failed on Windows. The
  `AppData/Roaming/Cursor/User/globalStorage/state.vscdb` candidate is now
  probed as well.

### Changed
- **The edit log's `removed_ids` now records the full dependency closure
  actually removed, matching the confirmed preview.** `commitExcise` logged
  only the raw seed ids while the write removes seeds plus their paired
  tool_result turns (`session.Excise` closure) and the confirmation preview
  already printed "including N pulled in by tool-call dependency". The audit
  entry now lists the closure in `removed_ids` and keeps the raw seeds under
  a new `seed_ids` field. New test `cmd/excise/commit_closure_test.go` cuts a
  tool_use turn end-to-end and asserts the log lists both the owner and the
  paired result.

## [0.9.0] — 2026-09-11

### Fixed
- **`repeated_file_edit` path hints no longer emit invalid UTF-8 for
  multibyte paths.** `shortPath` (internal/suggest/heuristics.go) tail-shortened
  a >40-byte path with the byte slice `p[len(p)-39:]`, which can start in the
  middle of a multibyte rune — for a CJK path the trigger reason embedded
  orphaned UTF-8 bytes (verified: 6 of 10 byte-alignment offsets produced
  invalid output, e.g. `"…\x98\x8e明明a/src/…"`), which then surfaced mangled
  in `excise suggest --json`. The path hint is now truncated on rune
  boundaries, the same treatment the v0.4 fix gave preview truncation. New
  test `internal/suggest/short_path_test.go` pins valid-UTF-8 output across
  byte alignments, end-to-end through `Score`.
- **Backfilled the missing changelog entries for 0.6.0 / 0.7.0 / 0.8.0**
  (this file lagged the shipped tags by three minor versions — its newest
  entry was 0.5.0). The changelog is now part of the release lockstep.

## [0.8.0] — 2026-08-28

### Fixed
- **Bumped the stale `var version` constant to `"0.8.0"`** (it read `"0.5.0"`
  on a v0.7.0 tree). goreleaser injects the tag for release binaries, but the
  documented `go install ...@latest` / `go build` paths do not, so
  `excise --version` misreported by two minor bumps. A new
  `cmd/excise/version_test.go` pins the in-source constant to the shipped
  version so future drift fails CI.
- **`is_error` is now honoured regardless of JSON spacing.** `looksLikeError`
  substring-matched the compact `"is_error":true` form only; real Claude Code
  tool_results (and excise's own fixture) use the spaced `"is_error": true`,
  so a failing tool_use turn whose content also lacked an error word was
  silently missed by the `tool_use_error_then_correction` heuristic — a false
  negative in the suggestion engine. The flag is now matched by a
  whitespace-insensitive regex.
- **An uppercase ` ```JSON ` rerank fence no longer discards a valid LLM
  verdict.** `parseRerankReply`'s fence strip was case-sensitive, so a model
  emitting ` ```JSON\n[...]` failed the JSON parse and `--llm` silently fell
  back to the heuristic ordering despite the model returning a valid rerank.
  The fence (and any language tag) is now stripped case-insensitively.
  New tests: `internal/suggest/looks_like_error_test.go`,
  `internal/llm/rerank_reply_fence_test.go`.

## [0.7.0] — 2026-07-28

### Fixed
- **`--top 0` ("all") is honoured under `--llm`.** The rerank path recomputed
  the shortlist as `max(top, top_n)`, which silently re-capped `--top 0` to
  the default `top_n=5` before the reranker saw it — re-introducing the v0.4
  `top_n` sentinel bug for the "all" sentinel (verified: 13 scored candidates
  sent only 5 to the LLM). The config `top_n` now only GROWS a real bound;
  `top == 0` stays unbounded.
- **A failed edit-log write no longer silently breaks the advertised
  rollback.** `commitExcise` swallowed `safety.LogEdit`'s error right after
  telling the user `excise rollback <snapID>`; on a cross-volume LogEdit
  failure the bare rollback then failed with "no destination path". The error
  is now surfaced as a non-fatal stderr warning with the
  `excise rollback <id> --to <path>` workaround (the snapshot stays valid).

## [0.6.0] — 2026-07-23

### Fixed
- **The m4 heuristics now fire on the production Cursor sqlite path.**
  `extractEditPaths` / `extractTextFromRaw` re-parsed `t.Raw` expecting the
  Cursor ENVELOPE shape `{"bubble":{...}}`, but the sqlite loader (the real
  `state.vscdb` install) stores the BARE bubble value — so `RepeatedFileEdit`
  never fired and the correction-phrase raw-text fallback returned `""`: a
  silent correctness regression with zero Cursor `Raw` test coverage. Both
  shapes are now accepted. New test `internal/suggest/heuristics_test.go`
  covers the envelope and bare-bubble shapes so the regression cannot return.

## [0.5.0] — 2026-07-17

### Added
- **`excise ping`** — new subcommand that sends a trivial one-token prompt to
  the configured LLM backend (Ollama or the opt-in remote backend) and reports
  whether it answered. Closes the v0.4 usability gap: the only prior way to
  verify a remote setup (API key / `base_url` / `provider` / `model`) was to
  run a full `excise suggest --llm` on a real session and watch for the silent
  stderr fallback warning, which conflated "my config is wrong" with "this
  session had nothing to rerank". `ping` needs no session; it reuses the SAME
  `OllamaClient.Generate` / `RemoteClient.Generate` transport (so the remote
  destination host is echoed to stderr by the existing trust-echo path — no new
  outbound surface). Opt-in (requires `--llm`); default backend unchanged;
  writes nothing; fail-soft (a backend failure exits 0; a malformed
  `excise.toml` exits 1). New files `cmd/excise/ping.go` +
  `cmd/excise/ping_test.go`.

### Fixed
- **The `suggest` footer and `pick` pre-mark line now report the real
  backend/host.** They previously hardcoded `"ollama"` and read `cfg.LLM.Host`
  (the Ollama-only field), so on a `backend=remote` run the stdout table read
  "reranked by ollama:gpt-4o-mini (host=http://localhost:11434)" — the
  destination host line contradicted the actual outbound call (only the stderr
  echo inside `RemoteClient.Generate` was correct). A new `Backend` field on
  `rankResult` plus an exported `llm.RemoteHost(provider, baseURL)` helper
  (reusing the existing host-resolution logic) make the reported backend/host
  match what ran. The Ollama path is bit-identical.
- **`CursorWriter` no longer silently truncates the live session on a
  mid-write failure.** `writeSidecar` and `writeJSONL` did
  `_ = bw.Flush(); tmp.Close(); return os.Rename(...)`, ignoring both errors;
  on a flush failure (disk full / ENOSPC) the rename still succeeded and left a
  truncated file the user believed was intact. For `writeJSONL` the rename
  target is the LIVE Cursor jsonl session — silent data loss. Both paths now
  mirror `ClaudeWriter`'s atomic-write guard: check `Flush` and `Close`,
  remove the tmp on failure, and surface the error before any rename.
- **Bumped the stale `var version` constant.** It still read `"0.3.0"` in the
  v0.4.0 tag. goreleaser injects the tag via ldflags for release binaries, but
  `go install ...@latest` (the documented install path) does not, so
  `excise --version` printed `"0.3.0"` on a v0.4.0 binary built via go install.
  Now `"0.5.0"`.

## [0.4.0] — 2026-06-20

### Added
- **Opt-in remote LLM rerank backend** (OpenAI / Anthropic / OpenRouter).
  Lifts the v0.3 deferral. New `internal/llm/remote.go` implements the existing
  `Reranker` interface (a new package member, not a refactor), so the rerank
  call site is unchanged — only transport + auth differ from the Ollama path.
- `excise.toml` `[llm]` block gains `backend` (`ollama` | `remote`), `provider`
  (`openai` | `anthropic` | `openrouter`), `api_key` / `api_key_env`, and
  `base_url`. New CLI overrides `--llm-backend` / `--llm-provider`.
- New testdata `claude_session_remote_rerank.jsonl` + a stubbed-remote test
  suite (`internal/llm/remote_test.go`) covering the OpenAI and Anthropic wire
  shapes, the auth-failure / missing-key / timeout fallbacks, and the stderr
  host echo. Live remote test gated behind `EXCISE_LIVE_REMOTE=1` (CI never
  calls a real provider).

### Changed
- **Trust contract preserved by design.** The default backend stays `ollama`
  (local-only); the remote path is reached only when `backend=remote` AND a key
  is supplied, and the destination host is echoed to stderr on every remote
  call so an outbound call is never silent. Same graceful fallback as the
  Ollama path: on auth failure / timeout / unreachable, warn on stderr and fall
  back to the heuristic ranking (exit 0).

### Fixed
- **`[llm].top_n` is now honored.** The documented knob was loaded, defaulted,
  validated and documented but never read — `rankCandidates` sized the LLM
  shortlist from the CLI `--top` arg only, making `top_n` a silent no-op. It now
  governs the LLM shortlist (`max(top, top_n)`).
- **Previews truncate on rune boundaries, not byte offsets.** `previewText`
  (`internal/session/loader.go`), `printList` (`cmd/excise/main.go`), and the
  TUI `truncate` (`internal/tui/model.go`) byte-sliced UTF-8 strings, which
  could split a multibyte rune (common for zh-CN sessions) and emit invalid
  UTF-8 into both the display and the Ollama rerank prompt. All three now cap by
  rune count.
- **Cursor sqlite cuts no longer risk clobbering the live database on
  rollback.** A Cursor `.vscdb` cut is non-destructive (it only writes a sidecar
  `<db>.excised.jsonl`), but `commitExcise` snapshotted/logged the live `.vscdb`
  as `source_path`, so `excise rollback <id>` could rename a stale snapshot over
  the user's current Cursor database. Snapshot + edit-log `source_path` now
  resolve via `session.WriteTarget` to the actual write target (the sidecar),
  never the live DB; first sidecar cuts (nothing to roll back to) skip the
  snapshot.

## [0.3.0] — 2026-05-23

### Added
- **Opt-in LLM rerank via local Ollama** (`--llm`). Layers a local model on
  top of the v0.2 heuristic shortlist: heuristic stays the cheap pre-filter,
  LLM only judges that shortlist and writes a one-line reason per turn.
- New flags `--llm`, `--llm-model`, `--llm-host` on both `suggest` and `pick`.
- New optional config file `excise.toml` (`./excise.toml` → `$XDG_CONFIG_HOME/excise/`
  → `~/.config/excise/`) with `[llm]` block: `host`, `model`, `top_n`, `timeout_sec`.
- `internal/llm/` package (tiny Ollama HTTP client + rerank logic + hard-coded
  prompt template) and `internal/config/` package (TOML loader with sane defaults).
- New testdata `claude_session_llm_rerank.jsonl` + cmd-level tests for the
  happy path, fallback path, and JSON-parse-failure path against a stubbed
  `Reranker`. Live-Ollama integration test gated behind `EXCISE_LIVE_OLLAMA=1`.

### Changed
- `suggest` and `pick` route the heuristic shortlist through the LLM reranker
  when `--llm` is set. Exit codes unchanged: 0 on success (incl. graceful
  fallback), 2 only on usage error.
- TUI shows per-turn `LLMReason` next to pre-marked turns when present.

### Fixed
- Test helper `NewStubReranker` was originally placed in `_test.go` (invisible
  across packages); moved to `internal/llm/stub.go` so cmd-level tests resolve.
- `go.sum` regenerated to match real `BurntSushi/toml@v1.4.0` checksum.

### Trust contract (unchanged from v0.1/v0.2)
- No outbound network beyond the user-configured Ollama host.
- No autocut. `--llm` only changes ranking; user still confirms every excision.
- No telemetry, no acceptance log, no cross-session learning.

### Still out of scope
- Remote LLM API key backends (OpenAI / Anthropic / OpenRouter) — deferred to v0.4.
- Streaming LLM output / partial-rerank UI.
- LLM + autocut combination.
- User-editable prompt template.

## [0.2.0] — 2026-05-18

Adds the heuristic **suggestion engine** — Excise now nominates the top-K
candidate turns to excise from a polluted session so users reviewing a
200-turn transcript don't have to scroll all 200 to find the 3 that should die.

The v0.1 trust premise is preserved: pure stdlib, zero network, no LLM, no
auto-cut. The scorer only suggests; the user still confirms in the TUI or
via `excise cut <range>`.

### Added — m4 (heuristic suggestion engine)

- New package `internal/suggest`:
  - `Score(*session.Session) []TurnScore` — pure function, no state crosses
    sessions, no learning.
  - Five heuristic triggers: `high_token_cost`, `repeated_file_edit`,
    `user_correction_follows_up`, `tool_use_error_then_correction`,
    `long_drift_no_tool_calls`.
  - Hand-curated bilingual (en + zh-CN) `CorrectionLexicon` with per-phrase
    weights.
- New subcommand `excise suggest [path]`:
  - Default top-5 candidates; `--top=N`, `--min-score=X`, `--json` flags.
  - Read-only — never modifies the file.
  - Same auto-discovery path as `excise pick`; respects `--tool=`.
- `excise pick` now pre-marks the top-K candidates in the TUI by default.
  Pre-marked turns render with a `[◆]` glyph (amber in the bubbletea
  driver) plus a "◆ suggested — press space to uncheck" legend. The
  user can still toggle freely; commit only honors the final `Marked`
  set. `--no-suggest` restores v0.1 behavior.
- Two new polluted-session fixtures (`testdata/claude_session_polluted.jsonl`
  and `testdata/cursor_session_polluted.jsonl`) — 47 turns each, with
  planted failures the scorer is asserted to surface in its top-5.
- Bilingual README updates (en + zh-CN) covering the new command and
  the example table from the plan §1.

### Not changed (deliberately)

- No new external dependencies. Pure stdlib + the v0.1 trio of bubbletea /
  lipgloss / cobra.
- `internal/session/*` untouched — same schema, same writer, same atomic
  guarantees.
- Trust premise (`zero network`, `no LLM`, `no auto-cut`) — unchanged.

[0.2.0]: https://github.com/SuperMarioYL/excise/releases/tag/v0.2.0

## [0.1.0] — 2026-05-18

The first publicly demoable release.

### Added — m1 (Claude Code support)

- `excise list [--session=<path>]` — render a turn table from a Claude Code JSONL
  session, with role, timestamp, token estimate, and a content preview.
- `excise pick` — interactive bubbletea TUI to mark turns for surgical removal,
  with a live "tokens before → after" header.
- `excise cut <range>` — non-interactive cut for scripted use
  (e.g. `excise cut 5-7,9`).
- Auto-discovery of the newest session under `~/.claude/projects/<dir-encoded-cwd>/`.
- Tool-call ↔ tool-result dependency tracking: excising a turn that owns
  `tool_use` blocks automatically removes the matching `tool_result` blocks, so
  the next assistant turn does not reference a phantom tool call.

### Added — m2 (Cursor support)

- Cursor `state.vscdb` reader (`~/Library/Application Support/Cursor/User/globalStorage/state.vscdb`)
  that decodes `bubbleId:<composerId>:<bubbleId>` rows into the same internal
  `Turn` shape as Claude Code sessions.
- Auto-detection via `--tool=auto|claude|cursor`; sniffs the input path.
- Graceful "no Cursor data found" path with a fixture-only unit test for users
  who do not have Cursor installed.

### Added — m3 (safety + rollback)

- Snapshot-before-write — every commit copies the original to
  `~/.excise/snapshots/<session-id>/<iso-timestamp>.jsonl.gz`.
- `excise rollback --list` and `excise rollback <snapshot-id>`.
- 30-day snapshot auto-prune on each commit.
- Append-only `edit_log.jsonl` records every excised turn (who/what/when).
- Dependency-aware refuse-or-warn when a cut would orphan a downstream tool
  reference.

### Added — release engineering

- Cross-platform CI (`.github/workflows/ci.yml`) running `go vet`, `go build`,
  `go test ./...` on Linux + macOS for Go 1.24.
- Bilingual README (en + zh-CN), shields.io badges, animated capsule-render
  header, and a 30-second asciinema demo above the fold.
- `BUILD_SETUP_NEXT_STEPS.md` covering one-time release setup
  (asciinema re-record, Homebrew tap, AUR PKGBUILD, `go install` publish).

[0.1.0]: https://github.com/SuperMarioYL/excise/releases/tag/v0.1.0
