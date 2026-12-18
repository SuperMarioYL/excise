package session

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// createCursorSQLiteDB builds a tiny state.vscdb-compatible sqlite database
// with a cursorDiskKV table. rows are key/value pairs as stored in sqlite.
func createCursorSQLiteDB(t *testing.T, path string, rows [][2]string) {
	t.Helper()
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skipf("sqlite3 CLI not available: %v", err)
	}
	var b strings.Builder
	b.WriteString("CREATE TABLE cursorDiskKV (key TEXT PRIMARY KEY, value TEXT);\n")
	for _, r := range rows {
		b.WriteString("INSERT INTO cursorDiskKV (key, value) VALUES (")
		b.WriteString(sqlQuote(r[0]))
		b.WriteString(", ")
		b.WriteString(sqlQuote(r[1]))
		b.WriteString(");\n")
	}
	cmd := exec.Command("sqlite3", path)
	cmd.Stdin = strings.NewReader(b.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 setup failed: %v\n%s", err, out)
	}
}

func sqlQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func bubbleRow(composer, bubbleID, text string) [2]string {
	return [2]string{
		"bubbleId:" + composer + ":" + bubbleID,
		`{"bubbleId":"` + bubbleID + `","type":1,"text":"` + text + `"}`,
	}
}

// fix-cursor-recut-loads-existing-sidecar: a second cut on a sqlite source
// used to reload the untouched live DB and regenerate the sidecar, reverting
// the first cut. With an existing sidecar loaded as the current transcript,
// successive cuts accumulate while the live state.vscdb stays untouched.
func TestCursorSQLiteRepeatedCutsAccumulateInSidecar(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "state.vscdb")
	createCursorSQLiteDB(t, db, [][2]string{
		bubbleRow("c1", "b-1", "first"),
		bubbleRow("c1", "b-2", "second"),
		bubbleRow("c1", "b-3", "third"),
		bubbleRow("c1", "b-4", "fourth"),
	})
	liveBefore, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}

	// First cut: load fresh DB, remove b-2, write sidecar.
	s1, err := (&CursorLoader{}).Load(db)
	if err != nil {
		t.Fatalf("first Load: %v", err)
	}
	if got := turnIDs(s1.Turns); got != "b-1,b-2,b-3,b-4" {
		t.Fatalf("first load order = %s", got)
	}
	if err := (&CursorWriter{}).Write(copyTurns(s1, Excise(s1.Turns, map[string]bool{"b-2": true}))); err != nil {
		t.Fatalf("first Write: %v", err)
	}

	// Second cut: Load must read the existing sidecar (not the live DB), so
	// b-2 stays gone and b-3 can be removed cumulatively.
	s2, err := (&CursorLoader{}).Load(db)
	if err != nil {
		t.Fatalf("second Load: %v", err)
	}
	if s2.SourcePath != db {
		t.Errorf("second load SourcePath = %q, want db path %q", s2.SourcePath, db)
	}
	if got := turnIDs(s2.Turns); got != "b-1,b-3,b-4" {
		t.Fatalf("second load should reflect existing sidecar; got %s", got)
	}
	if err := (&CursorWriter{}).Write(copyTurns(s2, Excise(s2.Turns, map[string]bool{"b-3": true}))); err != nil {
		t.Fatalf("second Write: %v", err)
	}

	sidecarBytes, err := os.ReadFile(db + ".excised.jsonl")
	if err != nil {
		t.Fatalf("read sidecar: %v", err)
	}
	sidecar := string(sidecarBytes)
	if strings.Contains(sidecar, "b-2") {
		t.Errorf("sidecar restored previously removed b-2:\n%s", sidecar)
	}
	if strings.Contains(sidecar, "b-3") {
		t.Errorf("sidecar still contains second-cut b-3:\n%s", sidecar)
	}
	if !strings.Contains(sidecar, "b-1") || !strings.Contains(sidecar, "b-4") {
		t.Errorf("sidecar is missing retained bubbles b-1/b-4:\n%s", sidecar)
	}
	// The sidecar must be a single envelope per row (not bubble-inside-bubble),
	// and reloading it must still yield intact turns with previews and tokens.
	assertCursorSidecar(t, db+".excised.jsonl", "c1", map[string]string{
		"b-1": "first",
		"b-4": "fourth",
	})
	assertCursorReloadedTurns(t, db, map[string]string{
		"b-1": "first",
		"b-4": "fourth",
	})

	// Third cut round-trip: loading the sidecar written by the second cut and
	// cutting again keeps the envelope single-layered and the remaining bubble
	// readable.
	s3, err := (&CursorLoader{}).Load(db)
	if err != nil {
		t.Fatalf("third Load: %v", err)
	}
	if err := (&CursorWriter{}).Write(copyTurns(s3, Excise(s3.Turns, map[string]bool{"b-4": true}))); err != nil {
		t.Fatalf("third Write: %v", err)
	}
	assertCursorSidecar(t, db+".excised.jsonl", "c1", map[string]string{"b-1": "first"})
	assertCursorReloadedTurns(t, db, map[string]string{"b-1": "first"})

	liveAfter, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	if string(liveAfter) != string(liveBefore) {
		t.Error("live state.vscdb bytes changed; it must never be modified")
	}
}

// assertCursorSidecar checks that every sidecar line is one valid
// cursorEnvelope whose bubble payload is the expected bare bubble object.
func assertCursorSidecar(t *testing.T, path, wantComposer string, want map[string]string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read sidecar: %v", err)
	}
	lines := nonEmptyLines(string(data))
	if len(lines) != len(want) {
		t.Fatalf("sidecar lines = %d, want %d:\n%s", len(lines), len(want), data)
	}
	for i, line := range lines {
		var env cursorEnvelope
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			t.Fatalf("sidecar line %d is not a JSON envelope: %v\n%s", i+1, err, line)
		}
		if env.ComposerID != wantComposer {
			t.Errorf("line %d composerId = %q, want %q", i+1, env.ComposerID, wantComposer)
		}
		var b cursorBubble
		if err := json.Unmarshal(env.Bubble, &b); err != nil {
			t.Fatalf("line %d bubble is not a bare bubble object (double-enveloped?): %v\n%s", i+1, err, line)
		}
		wantText, ok := want[b.BubbleID]
		if !ok {
			t.Fatalf("line %d has unexpected bubbleId %q; want one of %v\n%s", i+1, b.BubbleID, want, line)
		}
		if b.Text != wantText {
			t.Errorf("line %d bubble %s text = %q, want %q (corrupted payload?)", i+1, b.BubbleID, b.Text, wantText)
		}
		if b.Type != 1 {
			t.Errorf("line %d bubble %s type = %d, want 1", i+1, b.BubbleID, b.Type)
		}
	}
}

// assertCursorReloadedTurns reloads the database (picking up the sidecar) and
// checks the turns still carry their IDs, previews, roles, and token estimates
// — what `excise list` renders.
func assertCursorReloadedTurns(t *testing.T, db string, want map[string]string) {
	t.Helper()
	s, err := (&CursorLoader{}).Load(db)
	if err != nil {
		t.Fatalf("reload sidecar: %v", err)
	}
	if len(s.Turns) != len(want) {
		t.Fatalf("reloaded turns = %d, want %d: %s", len(s.Turns), len(want), turnIDs(s.Turns))
	}
	for _, turn := range s.Turns {
		wantText, ok := want[turn.ID]
		if !ok {
			t.Errorf("reloaded unexpected turn id %q", turn.ID)
			continue
		}
		if turn.Preview != wantText {
			t.Errorf("reloaded turn %s preview = %q, want %q", turn.ID, turn.Preview, wantText)
		}
		if turn.Role != RoleUser {
			t.Errorf("reloaded turn %s role = %q, want user", turn.ID, turn.Role)
		}
		if turn.TokenEst == 0 {
			t.Errorf("reloaded turn %s token estimate = 0 (empty bubble?)", turn.ID)
		}
	}
}

// A first cut on a fresh DB still produces the same sidecar shape and leaves
// the live database untouched.
func TestCursorSQLiteFirstCutFreshDB(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "fresh.vscdb")
	createCursorSQLiteDB(t, db, [][2]string{
		bubbleRow("c1", "b-1", "first"),
		bubbleRow("c1", "b-2", "second"),
	})
	liveBefore, _ := os.ReadFile(db)
	s, err := (&CursorLoader{}).Load(db)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := (&CursorWriter{}).Write(copyTurns(s, Excise(s.Turns, map[string]bool{"b-1": true}))); err != nil {
		t.Fatalf("Write: %v", err)
	}
	sidecar, err := os.ReadFile(db + ".excised.jsonl")
	if err != nil {
		t.Fatalf("read sidecar: %v", err)
	}
	if strings.Contains(string(sidecar), "b-1") || !strings.Contains(string(sidecar), "b-2") {
		t.Errorf("unexpected fresh sidecar content:\n%s", sidecar)
	}
	liveAfter, _ := os.ReadFile(db)
	if string(liveAfter) != string(liveBefore) {
		t.Error("live state.vscdb changed on a first sidecar cut")
	}
}

func copyTurns(s *Session, turns []Turn) *Session {
	clone := *s
	clone.Turns = turns
	return &clone
}

func turnIDs(turns []Turn) string {
	ids := make([]string, len(turns))
	for i, t := range turns {
		ids[i] = t.ID
	}
	return strings.Join(ids, ",")
}
