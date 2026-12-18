package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fix-cursor-sqlite-preserve-malformed-bubbles: loadSqlite used to `continue`
// past json.Unmarshal failures, silently dropping malformed bubble rows from
// list output and from the committed sidecar. They must now be retained as
// clearly marked system placeholders with a stderr warning.
func TestCursorSQLiteMalformedBubblesPreserved(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "state.vscdb")
	createCursorSQLiteDB(t, db, [][2]string{
		bubbleRow("c1", "b-1", "valid one"),
		bubbleRow("c1", "b-2", "valid two"),
		{"bubbleId:c1:b-bad-empty", ""},
		{"bubbleId:c1:b-bad-trunc", `{"text":`},
		{"bubbleId:c1:b-bad-scalar", `42`},
	})

	stderrText := captureStderr(t, func() {
		s, err := (&CursorLoader{}).Load(db)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if len(s.Turns) != 5 {
			t.Fatalf("turns = %d, want 5 (2 valid + 3 placeholders): %s", len(s.Turns), turnIDs(s.Turns))
		}
		placeholders := 0
		for _, turn := range s.Turns {
			if strings.HasPrefix(turn.ID, "b-bad-") {
				placeholders++
				if turn.Role != RoleSystem {
					t.Errorf("placeholder %s role = %s, want system", turn.ID, turn.Role)
				}
				if !strings.Contains(turn.Preview, "unparseable Cursor bubble") {
					t.Errorf("placeholder %s preview = %q, want clearly marked unparseable marker", turn.ID, turn.Preview)
				}
			}
		}
		if placeholders != 3 {
			t.Errorf("preserved placeholders = %d, want 3", placeholders)
		}

		// A cut must keep the placeholders in the sidecar instead of writing a
		// silently incomplete file.
		cut := copyTurns(s, Excise(s.Turns, map[string]bool{"b-1": true}))
		if err := (&CursorWriter{}).Write(cut); err != nil {
			t.Fatalf("Write: %v", err)
		}
		sidecar, err := os.ReadFile(db + ".excised.jsonl")
		if err != nil {
			t.Fatalf("read sidecar: %v", err)
		}
		lines := nonEmptyLines(string(sidecar))
		if len(lines) != 4 {
			t.Errorf("sidecar lines = %d, want 4 (valid b-2 + 3 placeholders):\n%s", len(lines), sidecar)
		}
		for _, id := range []string{"b-bad-empty", "b-bad-trunc", "b-bad-scalar"} {
			if !strings.Contains(string(sidecar), id) {
				t.Errorf("sidecar lost malformed bubble id %s:\n%s", id, sidecar)
			}
		}
		// Reloading the sidecar through the loader must still expose all four
		// rows (valid bubble + preserved placeholder rows) with their original
		// ids and clearly marked system-placeholder previews.
		reloaded, err := (&CursorLoader{}).Load(db)
		if err != nil {
			t.Fatalf("reload sidecar: %v", err)
		}
		if len(reloaded.Turns) != 4 {
			t.Errorf("reloaded sidecar turns = %d, want 4 (none silently dropped)", len(reloaded.Turns))
		}
		for _, turn := range reloaded.Turns {
			if !strings.HasPrefix(turn.ID, "b-bad-") {
				continue
			}
			if turn.Role != RoleSystem {
				t.Errorf("reloaded placeholder %s role = %s, want system", turn.ID, turn.Role)
			}
			if !strings.Contains(turn.Preview, "unparseable Cursor bubble") {
				t.Errorf("reloaded placeholder %s preview = %q, want clearly marked marker", turn.ID, turn.Preview)
			}
		}
	})
	if !strings.Contains(stderrText, "malformed Cursor bubble") {
		t.Errorf("expected stderr warning about malformed bubbles, got %q", stderrText)
	}
	for _, id := range []string{"b-bad-empty", "b-bad-trunc", "b-bad-scalar"} {
		if !strings.Contains(stderrText, id) {
			t.Errorf("stderr warning should name malformed id %s; got %q", id, stderrText)
		}
	}
}

// The JSONL control with the same malformed payload shapes keeps preserving
// every row as before.
func TestCursorJSONLMalformedControlPreserved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cursor.jsonl")
	content := strings.Join([]string{
		`{"composerId":"c1","bubble":{"bubbleId":"b-1","type":1,"text":"valid one"}}`,
		`{"composerId":"c1","bubble":{"bubbleId":"b-2","type":1,"text":"valid two"}}`,
		`{"composerId":"c1","bubble":""}`,
		`{"composerId":"c1","bubble":"{\"text\":"}`,
		`{"composerId":"c1","bubble":42}`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := (&CursorLoader{}).Load(path)
	if err != nil {
		t.Fatalf("Load jsonl: %v", err)
	}
	if len(s.Turns) != 5 {
		t.Fatalf("JSONL control turns = %d, want 5 preserved rows: %s", len(s.Turns), turnIDs(s.Turns))
	}
}

// A fully valid sqlite DB still loads the same turns and writes the same
// sidecar as before.
func TestCursorSQLiteValidDBUnchanged(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "valid.vscdb")
	createCursorSQLiteDB(t, db, [][2]string{
		bubbleRow("c1", "b-1", "one"),
		bubbleRow("c1", "b-2", "two"),
	})
	s, err := (&CursorLoader{}).Load(db)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := turnIDs(s.Turns); got != "b-1,b-2" {
		t.Fatalf("valid DB turns = %s", got)
	}
	if err := (&CursorWriter{}).Write(s); err != nil {
		t.Fatalf("Write: %v", err)
	}
	sidecar, err := os.ReadFile(db + ".excised.jsonl")
	if err != nil {
		t.Fatalf("read sidecar: %v", err)
	}
	if got := len(nonEmptyLines(string(sidecar))); got != 2 {
		t.Errorf("valid DB sidecar lines = %d, want 2", got)
	}
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stderr-*.txt")
	if err != nil {
		t.Fatalf("create stderr capture: %v", err)
	}
	orig := os.Stderr
	os.Stderr = f
	func() {
		defer func() { os.Stderr = orig }()
		fn()
	}()
	if err := f.Close(); err != nil {
		t.Fatalf("close stderr capture: %v", err)
	}
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatalf("read stderr capture: %v", err)
	}
	return string(data)
}
