package tui

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/SuperMarioYL/excise/internal/session"
)

// TestTruncateRuneSafe locks in the v0.4 multibyte fix: truncating a long
// zh-CN string must cut on a rune boundary, never mid-rune (which would render
// a replacement glyph in the TUI).
func TestTruncateRuneSafe(t *testing.T) {
	long := strings.Repeat("汉", 100)
	out := truncate(long, 20)
	if r := []rune(out); len(r) > 20 {
		t.Errorf("truncate kept %d runes, want <= 20", len(r))
	}
	if strings.ContainsRune(out, '�') {
		t.Errorf("truncate produced a replacement rune (split a multibyte rune): %q", out)
	}
	// Short strings pass through untouched.
	if got := truncate("汉字", 5); got != "汉字" {
		t.Errorf("short string mutated: got %q", got)
	}
}

// TestShortTurnIDRuneSafe pins the rune-boundary truncation used for turn ids
// in diffs and dependency warnings: a multibyte id must never be sliced mid-rune.
func TestShortTurnIDRuneSafe(t *testing.T) {
	id := "汉字汉字汉字汉字汉" // 9 runes, 27 bytes
	got := short(id)
	if !utf8.ValidString(got) {
		t.Fatalf("short(%q) = %q is not valid UTF-8", id, got)
	}
	if n := utf8.RuneCountInString(got); n > 8 {
		t.Errorf("short kept %d runes, want <= 8", n)
	}
	if got := short("u-0003"); got != "u-0003" {
		t.Errorf("short ASCII = %q, want u-0003", got)
	}
}

func TestDiffSummaryDependencyAndWarnings(t *testing.T) {
	s := &session.Session{
		Tool: session.ToolClaude,
		Turns: []session.Turn{
			{ID: "a-tool", Role: session.RoleAssistant, TokenEst: 20, Preview: "calling",
				ToolCalls: []session.ToolCall{{ID: "tc-1", Name: "Bash"}}},
			{ID: "u-result", Role: session.RoleUser, TokenEst: 5, Preview: "result",
				ToolResults: []session.ToolResult{{ToolUseID: "tc-1"}}},
		},
	}
	out := DiffSummary(s, map[string]bool{"a-tool": true})
	for _, want := range []string{
		"Will remove 2 turn(s) (including 1 pulled in by tool-call dependency):",
		"  - a-tool  [assistant] ~20t  calling",
		"  - u-result  [user] ~5t  result (dep)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("DiffSummary missing %q; got:\n%s", want, out)
		}
	}
	warnOut := DiffSummary(s, map[string]bool{"u-result": true})
	if !strings.Contains(warnOut, "Warnings (dependency-aware):") {
		t.Errorf("expected dependency warning for cutting a tool_result without its owner; got:\n%s", warnOut)
	}
	if !utf8.ValidString(DiffSummary(&session.Session{Turns: []session.Turn{{ID: "汉字汉字汉字汉字汉", Role: session.RoleUser}}}, map[string]bool{"汉字汉字汉字汉字汉": true})) {
		t.Errorf("DiffSummary with multibyte id is not valid UTF-8")
	}
}

func fakeSession() *session.Session {
	return &session.Session{
		Tool: session.ToolClaude,
		Turns: []session.Turn{
			{ID: "u-1", Role: session.RoleUser, TokenEst: 10, Preview: "hi"},
			{ID: "a-1", Role: session.RoleAssistant, TokenEst: 100, Preview: "hello there friend"},
			{ID: "u-2", Role: session.RoleUser, TokenEst: 5, Preview: "thanks"},
		},
	}
}

func TestModelMoveAndMark(t *testing.T) {
	m := NewModel(fakeSession())
	if m.Cursor != 0 {
		t.Fatalf("cursor = %d, want 0", m.Cursor)
	}
	m.MoveDown()
	m.MoveDown()
	m.MoveDown() // clamp
	if m.Cursor != 2 {
		t.Errorf("cursor = %d, want 2", m.Cursor)
	}
	m.ToggleMark()
	if !m.Marked["u-2"] {
		t.Errorf("expected u-2 marked")
	}
	m.ToggleMark()
	if m.Marked["u-2"] {
		t.Errorf("expected u-2 unmarked")
	}
}

func TestModelTokensAfter(t *testing.T) {
	m := NewModel(fakeSession())
	m.Cursor = 1
	m.ToggleMark() // mark a-1 (100 tokens)
	if got, want := m.TokensBefore(), 115; got != want {
		t.Errorf("before = %d, want %d", got, want)
	}
	if got, want := m.TokensAfter(), 15; got != want {
		t.Errorf("after = %d, want %d", got, want)
	}
}

func TestRenderListHasCursorAndMark(t *testing.T) {
	m := NewModel(fakeSession())
	m.Cursor = 1
	m.ToggleMark()
	out := m.RenderList()
	if !strings.Contains(out, "> [x]") {
		t.Errorf("expected cursor+mark in render, got:\n%s", out)
	}
}
