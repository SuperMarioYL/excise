package session

import (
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
	liveAfter, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	if string(liveAfter) != string(liveBefore) {
		t.Error("live state.vscdb bytes changed; it must never be modified")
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
