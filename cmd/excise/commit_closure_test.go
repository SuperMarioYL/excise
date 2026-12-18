package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SuperMarioYL/excise/internal/session"
)

// TestCommitExciseLogsFullClosure locks in the v0.10.0 audit fix:
// commitExcise used to write removed_ids from the raw seeds only, while the
// write removes the full dependency closure (a cut tool_use turn pulls in its
// paired tool_result turn) and the confirmation preview already advertised
// that closure. The edit log — the "audit every cut" contract of
// internal/safety — must record what was actually removed.
func TestCommitExciseLogsFullClosure(t *testing.T) {
	// Isolate ~/.excise into a temp HOME so the real edit log is untouched.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	// A real, loadable, writable Claude session: cutting assistant turn a-100
	// (which owns a tool_use) must also remove its paired tool_result turn
	// u-101 via the dependency closure.
	src := filepath.Join(t.TempDir(), "session.jsonl")
	fixture := filepath.Join("..", "..", "testdata", "claude_session_with_tools.jsonl")
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatalf("write src copy: %v", err)
	}
	s, err := session.LoadAuto(src)
	if err != nil {
		t.Fatalf("LoadAuto: %v", err)
	}

	// Capture stderr (commitExcise prints there); force/yes skip the
	// dependency abort and the stdin prompt.
	origStderr := os.Stderr
	capFile, err := os.CreateTemp("", "excise-stderr-*.txt")
	if err != nil {
		t.Fatalf("create capture: %v", err)
	}
	capPath := capFile.Name()
	t.Cleanup(func() { _ = os.Remove(capPath) })
	os.Stderr = capFile

	gf := &globalFlags{yes: true, force: true}
	commitErr := commitExcise(s, map[string]bool{"a-100": true}, gf, "cut test")

	os.Stderr = origStderr
	capFile.Close()
	if commitErr != nil {
		t.Fatalf("commitExcise returned %v", commitErr)
	}

	// The surviving file must show the closure took effect: both a-100 (owner)
	// and u-101 (paired tool_result) are gone. Compare uuid FIELDS — raw
	// substring matching would hit surviving turns' parentUuid references.
	after, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	surviving := map[string]bool{}
	for _, line := range strings.Split(string(after), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var row struct {
			UUID string `json:"uuid"`
		}
		if json.Unmarshal([]byte(line), &row) == nil && row.UUID != "" {
			surviving[row.UUID] = true
		}
	}
	if surviving["a-100"] || surviving["u-101"] {
		t.Errorf("dependency closure not applied to the file: a-100/u-101 still present (surviving=%v)", surviving)
	}

	// The edit log must list BOTH ids under removed_ids and keep the raw seed
	// under seed_ids.
	logPath := filepath.Join(home, ".excise", "edit_log.jsonl")
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read edit log: %v", err)
	}
	var entry map[string]any
	if err := json.Unmarshal(raw, &entry); err != nil {
		t.Fatalf("decode edit log entry: %v", err)
	}
	removed := idSet(entry["removed_ids"])
	if !removed["a-100"] || !removed["u-101"] {
		t.Errorf("removed_ids = %v, want it to contain the full closure {a-100, u-101}", entry["removed_ids"])
	}
	seeds := idSet(entry["seed_ids"])
	if len(seeds) != 1 || !seeds["a-100"] {
		t.Errorf("seed_ids = %v, want exactly [a-100]", entry["seed_ids"])
	}
}

func idSet(v any) map[string]bool {
	out := map[string]bool{}
	arr, ok := v.([]any)
	if !ok {
		return out
	}
	for _, e := range arr {
		if s, ok := e.(string); ok {
			out[s] = true
		}
	}
	return out
}

// fix-cursor-recut-loads-existing-sidecar: two sequential cuts on one
// state.vscdb must accumulate in the sidecar and log the delta of the second
// cut (matching its confirmed preview), not revert the first cut by rebuilding
// from the live database.
func TestCursorRecutAccumulatesAndLogsDelta(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	dir := t.TempDir()
	db := filepath.Join(dir, "state.vscdb")
	createCursorDBAt(t, db, [][2]string{
		cursorBubbleRow("c1", "b-1", "one"),
		cursorBubbleRow("c1", "b-2", "two"),
		cursorBubbleRow("c1", "b-3", "three"),
		cursorBubbleRow("c1", "b-4", "four"),
	})
	liveBefore, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	gf := &globalFlags{yes: true, force: true}

	s1, err := session.LoadWithTool(session.ToolCursor, db)
	if err != nil {
		t.Fatalf("first load: %v", err)
	}
	if err := commitExcise(s1, map[string]bool{"b-2": true}, gf, "cut 2"); err != nil {
		t.Fatalf("first commit: %v", err)
	}

	s2, err := session.LoadWithTool(session.ToolCursor, db)
	if err != nil {
		t.Fatalf("second load: %v", err)
	}
	var ids2 []string
	for _, turn := range s2.Turns {
		ids2 = append(ids2, turn.ID)
	}
	if strings.Join(ids2, ",") != "b-1,b-3,b-4" {
		t.Fatalf("second load turns = %v, want sidecar state [b-1 b-3 b-4]", ids2)
	}

	// Capture the confirmation preview printed by commitExcise.
	origStdout := os.Stdout
	capFile, err := os.CreateTemp(t.TempDir(), "stdout-*.txt")
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = capFile
	commitErr := commitExcise(s2, map[string]bool{"b-3": true}, gf, "cut 3")
	os.Stdout = origStdout
	_ = capFile.Close()
	if commitErr != nil {
		t.Fatalf("second commit: %v", commitErr)
	}
	previewBytes, _ := os.ReadFile(capFile.Name())
	preview := string(previewBytes)
	if !strings.Contains(preview, "b-3") || !strings.Contains(preview, "Will remove 1 turn(s)") {
		t.Errorf("second preview did not advertise removing b-3:\n%s", preview)
	}

	sidecar, err := os.ReadFile(db + ".excised.jsonl")
	if err != nil {
		t.Fatalf("read final sidecar: %v", err)
	}
	final := string(sidecar)
	if strings.Contains(final, "b-2") || strings.Contains(final, "b-3") {
		t.Errorf("final sidecar should omit both b-2 and b-3:\n%s", final)
	}
	if !strings.Contains(final, "b-1") || !strings.Contains(final, "b-4") {
		t.Errorf("final sidecar missing retained b-1/b-4:\n%s", final)
	}
	liveAfter, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	if string(liveAfter) != string(liveBefore) {
		t.Error("live state.vscdb bytes changed")
	}

	entries := editLogEntries(t, home)
	if len(entries) != 2 {
		t.Fatalf("edit log entries = %d, want 2", len(entries))
	}
	secondRemoved := idSet(entries[1]["removed_ids"])
	if len(secondRemoved) != 1 || !secondRemoved["b-3"] {
		t.Errorf("second entry removed_ids = %v, want delta [b-3]", entries[1]["removed_ids"])
	}
	secondSeeds := idSet(entries[1]["seed_ids"])
	if len(secondSeeds) != 1 || !secondSeeds["b-3"] {
		t.Errorf("second entry seed_ids = %v, want [b-3]", entries[1]["seed_ids"])
	}
}
