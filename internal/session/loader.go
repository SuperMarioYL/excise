// Package session loads, mutates, and writes coding-agent transcripts.
//
// The package defines a tool-agnostic Turn / Session model plus a single
// Excise(set<turn_id>) operation that preserves four invariants:
//
//  1. Removing a turn that owns tool_use blocks removes the paired
//     tool_result turns.
//  2. Removing a tool_result turn requires (or warns about) removing the
//     originating tool_use turn.
//  3. The ordering of surviving turns is preserved; their stable IDs are
//     preserved as well.
//  4. Writes are atomic: snapshot first, write to a tmp file, rename.
//
// Two concrete loaders are provided: claude.go (Claude Code JSONL) and
// cursor.go (Cursor state.vscdb sqlite).
package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Tool identifies which coding-agent format a Session originated from.
type Tool string

const (
	ToolClaude  Tool = "claude"
	ToolCursor  Tool = "cursor"
	ToolUnknown Tool = "unknown"
)

// Role is the speaker of a single Turn. We collapse Claude's `system` /
// `tool_result` types and Cursor's numeric types down to a small enum so the
// TUI does not need to know about format-specific edge cases.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"   // a turn whose payload is purely a tool_result
	RoleSystem    Role = "system" // meta / system / queue rows
)

// ToolCall represents a single tool_use block owned by a Turn.
type ToolCall struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ToolResult represents a single tool_result block owned by a Turn.
type ToolResult struct {
	ToolUseID string `json:"tool_use_id"`
}

// Turn is one logical entry in a transcript. ID is stable across edits.
//
// Raw holds the original on-disk JSON line (Claude) or sqlite value (Cursor)
// so writer.go can re-emit untouched bytes for surviving turns and avoid
// lossy round-trips through our model.
type Turn struct {
	ID          string // stable id (Claude uuid; Cursor bubbleId)
	ParentID    string // parentUuid / parentBubbleId, "" if root
	Role        Role
	Timestamp   time.Time
	Preview     string       // first ~120 chars of textual content
	TokenEst    int          // very rough token estimate (chars / 4)
	ToolCalls   []ToolCall   // tool_use blocks owned by this turn
	ToolResults []ToolResult // tool_result blocks owned by this turn
	Raw         []byte       // verbatim original payload
	Meta        any          // format-specific metadata (loader's own struct)
}

// Session is an ordered list of Turn plus the metadata needed to write it
// back to disk in the same format it was loaded from.
type Session struct {
	Tool       Tool
	SourcePath string // file path (Claude) or sqlite path (Cursor)
	ComposerID string // Cursor only: bubble group id
	SessionID  string // Claude only: session uuid; Cursor: composer uuid
	Turns      []Turn
	// TargetIdentity records the write target's on-disk identity at load time.
	// commitExcise re-stats before mutating the file so a turn appended after
	// load is never silently overwritten. Nil for sessions constructed without
	// a loader (tests), which disables the check.
	TargetIdentity *TargetIdentity
}

// TargetIdentity is the stat snapshot taken when a session is loaded.
type TargetIdentity struct {
	Path        string
	Exists      bool
	Size        int64
	ModTimeNano int64
	info        os.FileInfo // identifies the inode so a same-size/same-mtime replacement is detected
}

func captureTargetIdentity(s *Session) {
	if s == nil {
		return
	}
	target := WriteTarget(s)
	if abs, err := filepath.Abs(target); err == nil {
		target = abs
	}
	id := &TargetIdentity{Path: target}
	if fi, err := os.Stat(target); err == nil && !fi.IsDir() {
		id.Exists = true
		id.Size = fi.Size()
		id.ModTimeNano = fi.ModTime().UnixNano()
		id.info = fi
	}
	s.TargetIdentity = id
}

// CheckTargetUnchanged compares the current write target against the identity
// recorded at load time. It returns a "session changed on disk" error when the
// file was modified or appeared/disappeared since load.
func (s *Session) CheckTargetUnchanged() error {
	if s == nil || s.TargetIdentity == nil {
		return nil
	}
	target := WriteTarget(s)
	if abs, err := filepath.Abs(target); err == nil {
		target = abs
	}
	id := s.TargetIdentity
	fi, err := os.Stat(target)
	if id.Exists {
		if err != nil {
			return fmt.Errorf("session changed on disk: %s is no longer accessible (%v); reload and retry", target, err)
		}
		if fi.IsDir() || fi.Size() != id.Size || fi.ModTime().UnixNano() != id.ModTimeNano ||
			(id.info != nil && !os.SameFile(id.info, fi)) {
			return fmt.Errorf("session changed on disk: %s was modified after it was loaded; reload and retry", target)
		}
		return nil
	}
	if err == nil {
		return fmt.Errorf("session changed on disk: %s appeared after the session was loaded; reload and retry", target)
	}
	return nil
}

// Loader is the contract every format reader satisfies.
type Loader interface {
	Detect(path string) bool
	Load(path string) (*Session, error)
}

// Writer is the contract every format writer satisfies. The implementation
// is responsible for honoring the atomic-write invariant.
type Writer interface {
	Write(s *Session) error
}

// Auto picks a Loader by sniffing path / extension. Falls back to Claude.
func Auto(path string) (Loader, error) {
	cl := &ClaudeLoader{}
	cu := &CursorLoader{}
	if cu.Detect(path) {
		return cu, nil
	}
	if cl.Detect(path) {
		return cl, nil
	}
	return nil, fmt.Errorf("could not detect tool format for %s (supported: claude jsonl, cursor vscdb)", path)
}

// LoadAuto is a convenience helper for the CLI.
func LoadAuto(path string) (*Session, error) {
	ld, err := Auto(path)
	if err != nil {
		return nil, err
	}
	return ld.Load(path)
}

// LoadWithTool forces a specific loader. A forced tool must match the file's
// detected format: running --tool cursor on a Claude JSONL (or vice versa)
// fails loudly instead of emitting unparseable turns.
func LoadWithTool(tool Tool, path string) (*Session, error) {
	switch tool {
	case ToolClaude:
		l := &ClaudeLoader{}
		if !l.Detect(path) {
			return nil, fmt.Errorf("format mismatch: %s is not a Claude Code JSONL session (--tool claude)", path)
		}
		return l.Load(path)
	case ToolCursor:
		l := &CursorLoader{}
		if !l.Detect(path) {
			return nil, fmt.Errorf("format mismatch: %s is not a Cursor session (--tool cursor)", path)
		}
		return l.Load(path)
	default:
		return LoadAuto(path)
	}
}

// DiscoverNewestClaude returns the most recently-modified Claude Code session
// jsonl under ~/.claude/projects/, searching across every project directory.
//
// It is the zero-arg invocation backbone of `excise`.
func DiscoverNewestClaude() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	root := filepath.Join(home, ".claude", "projects")
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("no Claude projects directory at %s", root)
	}

	type cand struct {
		path string
		mod  time.Time
	}
	var best cand
	walkErr := filepath.WalkDir(root, func(p string, d os.DirEntry, werr error) error {
		if werr != nil {
			return nil // skip unreadable entries, keep walking
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(p, ".jsonl") {
			return nil
		}
		fi, ferr := d.Info()
		if ferr != nil {
			return nil
		}
		if fi.ModTime().After(best.mod) {
			best = cand{path: p, mod: fi.ModTime()}
		}
		return nil
	})
	if walkErr != nil {
		return "", walkErr
	}
	if best.path == "" {
		return "", fmt.Errorf("no .jsonl session files under %s", root)
	}
	return best.path, nil
}

// estimateTokens is a very rough heuristic. We do not import a tokenizer
// because (a) the user has already paid the inference cost and we are not
// billing them, and (b) accuracy matters less than transparency — the header
// just gives the user a sense of "did this cut save anything meaningful."
func estimateTokens(s string) int {
	if s == "" {
		return 0
	}
	// 4 chars per token is the rule-of-thumb for English; we are happy
	// to be 30% off in either direction.
	return (len(s) + 3) / 4
}

// previewText shortens text to about 120 chars on a single line.
func previewText(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// collapse whitespace
	var b strings.Builder
	prevSpace := false
	runes := 0
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			r = ' '
		}
		if r == ' ' {
			if prevSpace {
				continue
			}
			prevSpace = true
		} else {
			prevSpace = false
		}
		b.WriteRune(r)
		runes++
		if runes >= 120 {
			break
		}
	}
	out := strings.TrimSpace(b.String())
	// Cap by rune count, not byte offset: byte-slicing a string that contains
	// multibyte UTF-8 (common for the zh-CN-first user base) can split a rune
	// and emit invalid UTF-8 into both the TUI and the Ollama rerank prompt.
	if r := []rune(out); len(r) > 117 {
		out = string(r[:117]) + "..."
	}
	return out
}

// SortByTimestamp ensures a stable display order. We rely on it after loading
// any format to make the TUI consistent.
//
// Turns with a zero timestamp (real Cursor bubbles carry no timestamp field;
// Claude preserved verbatim rows never get one) compare as equal to
// everything, so the stable sort keeps them at their load position instead of
// floating them to the front — reordering them would violate invariant 3 and
// scramble sessions whose bubbles all lack timestamps (the lexicographic
// UUID tie-break this sort used before v0.10.0 shuffled real Cursor
// conversations into random order).
func SortByTimestamp(turns []Turn) {
	sort.SliceStable(turns, func(i, j int) bool {
		if turns[i].Timestamp.IsZero() || turns[j].Timestamp.IsZero() {
			return false
		}
		return turns[i].Timestamp.Before(turns[j].Timestamp)
	})
}

// dumpJSONLine encodes v as a single JSON line with no HTML-escaping.
// Used by the writer when round-tripping a turn whose Raw bytes we want to
// re-emit cleanly.
func dumpJSONLine(v any) ([]byte, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	out := []byte(b.String())
	// json.Encoder appends a newline; the caller wants that.
	return out, nil
}
