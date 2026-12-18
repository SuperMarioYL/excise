package safety

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fix-snapshot-prune-across-sessions: BeforeWrite used to prune only the
// current session's snapshot directory. Expired snapshots under other session
// directories must now be deleted too, while fresh snapshots and unrelated
// files survive.
func TestPruneOldSnapshotsAcrossSessions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	root := filepath.Join(home, ".excise")
	oldDir := filepath.Join(root, "snapshots", "old-session")
	curDir := filepath.Join(root, "snapshots", "current-session")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(curDir, 0o755); err != nil {
		t.Fatal(err)
	}

	oldTime := time.Now().Add(-40 * 24 * time.Hour)
	mustWriteFile := func(path, content string, mtime time.Time) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}

	oldOther := filepath.Join(oldDir, "old.jsonl.gz")
	freshOther := filepath.Join(oldDir, "fresh.jsonl.gz")
	nonSnapshot := filepath.Join(oldDir, "notes.txt")
	oldCurrent := filepath.Join(curDir, "old-current.jsonl.gz")
	outsideRoot := filepath.Join(root, "edit_log.jsonl")
	mustWriteFile(oldOther, "old", oldTime)
	mustWriteFile(freshOther, "fresh", time.Now())
	mustWriteFile(nonSnapshot, "note", oldTime)
	mustWriteFile(oldCurrent, "old", oldTime)
	mustWriteFile(outsideRoot, "log", oldTime)

	src := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(src, []byte(`{"t":1}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	snap, err := BeforeWrite("current-session", src)
	if err != nil {
		t.Fatalf("BeforeWrite: %v", err)
	}

	if _, err := os.Stat(oldOther); !os.IsNotExist(err) {
		t.Errorf("expired snapshot in another session dir survived: %v", err)
	}
	if _, err := os.Stat(freshOther); err != nil {
		t.Errorf("fresh snapshot in other session dir was removed: %v", err)
	}
	if _, err := os.Stat(oldCurrent); !os.IsNotExist(err) {
		t.Errorf("expired snapshot in current session dir survived: %v", err)
	}
	if _, err := os.Stat(snap.Path); err != nil {
		t.Errorf("newly written snapshot missing: %v", err)
	}
	if _, err := os.Stat(nonSnapshot); err != nil {
		t.Errorf("non-snapshot file was removed: %v", err)
	}
	if _, err := os.Stat(outsideRoot); err != nil {
		t.Errorf("file outside the snapshots root was removed: %v", err)
	}
}
