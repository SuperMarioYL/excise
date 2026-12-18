package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func runeLen(s string) int { return len([]rune(s)) }

// fix-preview-rune-budget: previewText counted bytes via Builder.Len(), so 60
// CJK characters were cut to 40 runes while 60 ASCII characters stayed whole.
// The budget must be counted in runes with the same 117-rune ellipsis cap.
func TestPreviewTextRuneBudget(t *testing.T) {
	cjk60 := strings.Repeat("汉", 60)
	ascii60 := strings.Repeat("a", 60)
	gotCJK60 := previewText(cjk60)
	gotASCII60 := previewText(ascii60)
	if runeLen(gotCJK60) != 60 || strings.HasSuffix(gotCJK60, "...") {
		t.Errorf("previewText(60 CJK) rune len = %d (suffix ...=%v), want 60 runes with no ellipsis",
			runeLen(gotCJK60), strings.HasSuffix(gotCJK60, "..."))
	}
	if runeLen(gotASCII60) != 60 || strings.HasSuffix(gotASCII60, "...") {
		t.Errorf("previewText(60 ASCII) rune len = %d, want 60 with no ellipsis", runeLen(gotASCII60))
	}
	if runeLen(gotCJK60) != runeLen(gotASCII60) {
		t.Errorf("60 CJK runes = %d vs 60 ASCII = %d; preview must be encoding-independent",
			runeLen(gotCJK60), runeLen(gotASCII60))
	}

	cjk130 := strings.Repeat("汉", 130)
	ascii130 := strings.Repeat("a", 130)
	for name, in := range map[string]string{"cjk130": cjk130, "ascii130": ascii130} {
		out := previewText(in)
		if !utf8.ValidString(out) {
			t.Errorf("%s preview is not valid UTF-8", name)
		}
		if !strings.HasSuffix(out, "...") {
			t.Errorf("%s preview = %q, want trailing ellipsis", name, out)
		}
		if runeLen(strings.TrimSuffix(out, "...")) != 117 {
			t.Errorf("%s preview body = %d runes, want 117", name, runeLen(strings.TrimSuffix(out, "...")))
		}
	}

	// Single-line whitespace collapsing is unchanged.
	if got := previewText("a\n\n\t b"); got != "a b" {
		t.Errorf("whitespace collapse = %q, want %q", got, "a b")
	}
}

// ClaudeLoader.Load over the same messages must produce matching Preview
// rune lengths.
func TestClaudeLoaderPreviewRuneBudget(t *testing.T) {
	cjk60 := strings.Repeat("汉", 60)
	cjk130 := strings.Repeat("汉", 130)
	ascii60 := strings.Repeat("a", 60)
	ascii130 := strings.Repeat("a", 130)
	contents := []string{cjk60, cjk130, ascii60, ascii130}
	wantRunes := []int{60, 120, 60, 120} // 130-rune inputs become 117 + "..."

	var lines []string
	for i, content := range contents {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		line, err := json.Marshal(map[string]any{
			"type":      role,
			"uuid":      "u-" + string(rune('a'+i)),
			"sessionId": "sess-preview",
			"timestamp": "2026-05-17T12:00:0" + string(rune('0'+i)) + ".000Z",
			"message": map[string]any{
				"role":    role,
				"content": content,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(line))
	}
	path := filepath.Join(t.TempDir(), "preview.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := (&ClaudeLoader{}).Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(s.Turns) != len(contents) {
		t.Fatalf("turns = %d, want %d", len(s.Turns), len(contents))
	}
	for i, turn := range s.Turns {
		if !utf8.ValidString(turn.Preview) {
			t.Errorf("turn %d preview is invalid UTF-8", i)
		}
		if got := runeLen(turn.Preview); got != wantRunes[i] {
			t.Errorf("turn %d preview rune len = %d, want %d", i, got, wantRunes[i])
		}
		if want := previewText(contents[i]); turn.Preview != want {
			t.Errorf("turn %d preview = %q, want previewText(content) = %q", i, turn.Preview, want)
		}
	}
}
