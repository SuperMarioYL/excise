package safety

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fix-editlog-scan-skips-malformed-lines: lookupSourcePath used to break its
// JSON decoder loop on the first malformed line, so a corrupt prefix hid every
// later snapshot and bare `rollback <id>` failed to resolve the destination.
func TestRollbackSkipsMalformedEditLogLines(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	src := filepath.Join(t.TempDir(), "session.jsonl")
	payload := []byte(`{"turn":"original"}` + "\n")
	if err := os.WriteFile(src, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	snap, err := BeforeWrite("sess-editlog", src)
	if err != nil {
		t.Fatalf("BeforeWrite: %v", err)
	}

	logPath := filepath.Join(home, ".excise", "edit_log.jsonl")
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"truncated":` + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := LogEdit(map[string]any{
		"snapshot":    snap.ID,
		"source_path": src,
		"command":     "cut test",
	}); err != nil {
		t.Fatalf("LogEdit: %v", err)
	}

	if err := os.WriteFile(src, []byte("CORRUPTED\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Rollback(snap.ID, ""); err != nil {
		t.Fatalf("Rollback with bare id after malformed log line: %v", err)
	}
	got, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Errorf("rollback content = %q, want original %q", got, payload)
	}
	// Malformed log lines are not rewritten by the lookup.
	logAfter, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logAfter), `{"truncated":`) {
		t.Errorf("lookup rewrote the edit log; malformed lines should remain untouched: %q", logAfter)
	}
}

// Control: a log containing only the valid entry behaves identically.
func TestRollbackValidEditLogControl(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	src := filepath.Join(t.TempDir(), "session.jsonl")
	payload := []byte(`{"turn":"control"}` + "\n")
	if err := os.WriteFile(src, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	snap, err := BeforeWrite("sess-editlog-control", src)
	if err != nil {
		t.Fatalf("BeforeWrite: %v", err)
	}
	if err := LogEdit(map[string]any{"snapshot": snap.ID, "source_path": src}); err != nil {
		t.Fatalf("LogEdit: %v", err)
	}
	_ = os.WriteFile(src, []byte("MUTATED\n"), 0o644)
	if err := Rollback(snap.ID, ""); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	got, _ := os.ReadFile(src)
	if string(got) != string(payload) {
		t.Errorf("control rollback content = %q, want %q", got, payload)
	}
}

// A known snapshot with no matching log entry still errors with a
// no-destination-path error and leaves files unchanged.
func TestRollbackUnknownEntryStillErrors(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	src := filepath.Join(t.TempDir(), "session.jsonl")
	payload := []byte(`{"turn":"untouched"}` + "\n")
	if err := os.WriteFile(src, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	snap, err := BeforeWrite("sess-no-entry", src)
	if err != nil {
		t.Fatalf("BeforeWrite: %v", err)
	}
	if err := LogEdit(map[string]any{"snapshot": "other/entry", "source_path": "/tmp/other"}); err != nil {
		t.Fatalf("LogEdit: %v", err)
	}
	_ = os.WriteFile(src, []byte("CURRENT\n"), 0o644)
	err = Rollback(snap.ID, "")
	if err == nil {
		t.Fatal("Rollback should fail when no edit-log entry resolves the destination")
	}
	if !strings.Contains(err.Error(), "no destination path") {
		t.Errorf("error = %v; want no-destination-path error", err)
	}
	after, _ := os.ReadFile(src)
	if string(after) != "CURRENT\n" {
		t.Errorf("failed rollback modified the file: %q", after)
	}
}
