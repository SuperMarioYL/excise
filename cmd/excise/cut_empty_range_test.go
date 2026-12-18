package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func editLogEntries(t *testing.T, home string) []map[string]any {
	t.Helper()
	path := filepath.Join(home, ".excise", "edit_log.jsonl")
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("open edit log: %v", err)
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	var out []map[string]any
	for {
		var entry map[string]any
		if err := dec.Decode(&entry); err != nil {
			break
		}
		out = append(out, entry)
	}
	return out
}

// fix-cut-reject-empty-range: "," and "" parsed to an empty seed set, so
// newCutCmd committed a snapshot, rewrote the file, and logged a phantom edit.
func TestCutRejectsEmptyRange(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	for _, spec := range []string{",", "", " , "} {
		t.Run("spec="+spec, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "claude_session_simple.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			src := filepath.Join(t.TempDir(), "session.jsonl")
			if err := os.WriteFile(src, data, 0o644); err != nil {
				t.Fatal(err)
			}
			fi, err := os.Stat(src)
			if err != nil {
				t.Fatal(err)
			}

			_, _, err = runRootCapture(t, []string{"cut", spec, src, "--yes"})
			if err == nil {
				t.Fatalf("cut %q --yes succeeded; want empty-range error", spec)
			}
			if !strings.Contains(err.Error(), "empty turn range") {
				t.Errorf("error = %v; want empty turn range", err)
			}
			after, err := os.ReadFile(src)
			if err != nil {
				t.Fatal(err)
			}
			if string(after) != string(data) {
				t.Error("empty-range cut modified the session file")
			}
			if fi2, err := os.Stat(src); err != nil || fi2.ModTime() != fi.ModTime() {
				t.Errorf("empty-range cut changed file mtime (err=%v)", err)
			}
			if snaps := snapshotFiles(t, home); len(snaps) != 0 {
				t.Errorf("empty-range cut created snapshots: %v", snaps)
			}
			if entries := editLogEntries(t, home); len(entries) != 0 {
				t.Errorf("empty-range cut wrote edit log entries: %v", entries)
			}

			// Same empty range with --dry-run reports no removal and writes nothing.
			_, _, err = runRootCapture(t, []string{"cut", spec, src, "--dry-run"})
			if err == nil {
				t.Fatalf("cut %q --dry-run should reject the empty range", spec)
			}
			if after2, _ := os.ReadFile(src); string(after2) != string(data) {
				t.Error("dry-run empty-range cut modified the session file")
			}
			if snaps := snapshotFiles(t, home); len(snaps) != 0 {
				t.Errorf("dry-run empty-range cut created snapshots: %v", snaps)
			}
		})
	}
}

// Control: a real range still commits, snapshots, and logs removed_ids/seed_ids.
func TestCutRealRangeControl(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "claude_session_simple.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, err := runRootCapture(t, []string{"cut", "2", src, "--yes"})
	if err != nil {
		t.Fatalf("cut 2 --yes: %v\nstderr: %s", err, stderr)
	}
	after, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(after), `"uuid":"a-0001"`) {
		t.Error("cut 2 did not remove a-0001")
	}
	if snaps := snapshotFiles(t, home); len(snaps) != 1 {
		t.Errorf("snapshots = %v, want one snapshot", snaps)
	}
	entries := editLogEntries(t, home)
	if len(entries) != 1 {
		t.Fatalf("edit log entries = %d, want 1", len(entries))
	}
	removed := idSet(entries[0]["removed_ids"])
	seeds := idSet(entries[0]["seed_ids"])
	if !removed["a-0001"] || !seeds["a-0001"] {
		t.Errorf("edit log entry = %v, want a-0001 in removed_ids and seed_ids", entries[0])
	}
}
