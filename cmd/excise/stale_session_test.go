package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SuperMarioYL/excise/internal/session"
)

const appendedClaudeTurn = `{"parentUuid":"a-0002","type":"user","uuid":"u-appended","sessionId":"sess-simple","timestamp":"2026-05-18T10:02:00.000Z","message":{"role":"user","content":"appended turn"}}`

func copySimpleFixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "claude_session_simple.jsonl"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write session copy: %v", err)
	}
	return path
}

func appendLine(t *testing.T, path, line string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open for append: %v", err)
	}
	if _, err := f.WriteString(line + "\n"); err != nil {
		f.Close()
		t.Fatalf("append turn: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close appended file: %v", err)
	}
}

func snapshotFiles(t *testing.T, home string) []string {
	t.Helper()
	root := filepath.Join(home, ".excise", "snapshots")
	var out []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && strings.HasSuffix(p, ".jsonl.gz") {
			out = append(out, p)
		}
		return nil
	})
	return out
}

// fix-stale-session-detects-disk-change: appending a turn between load and
// commit must abort with a clear non-zero error before snapshotting or
// rewriting, leaving both the file and bookkeeping untouched.
func TestCommitAbortsWhenSessionChangedOnDisk(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	src := copySimpleFixture(t)
	s, err := session.LoadAuto(src)
	if err != nil {
		t.Fatalf("LoadAuto: %v", err)
	}
	appendLine(t, src, appendedClaudeTurn)
	before, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}

	gf := &globalFlags{yes: true, force: true}
	err = commitExcise(s, map[string]bool{"u-0003": true}, gf, "cut test")
	if err == nil {
		t.Fatal("commitExcise succeeded after the session changed on disk; want a disk-change error")
	}
	if !strings.Contains(err.Error(), "changed on disk") {
		t.Errorf("error = %v; want a message mentioning 'changed on disk'", err)
	}
	after, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Error("aborted commit modified the session file")
	}
	if snaps := snapshotFiles(t, home); len(snaps) != 0 {
		t.Errorf("aborted commit created snapshot(s): %v", snaps)
	}
	if _, err := os.Stat(filepath.Join(home, ".excise", "edit_log.jsonl")); err == nil {
		t.Error("aborted commit wrote an edit-log entry")
	}
}

// Control: a turn appended BEFORE load is part of the loaded transcript and
// survives the cut normally.
func TestCommitPreservesTurnAppendedBeforeLoad(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	src := copySimpleFixture(t)
	appendLine(t, src, appendedClaudeTurn)
	s, err := session.LoadAuto(src)
	if err != nil {
		t.Fatalf("LoadAuto: %v", err)
	}
	gf := &globalFlags{yes: true, force: true}
	if err := commitExcise(s, map[string]bool{"u-0003": true}, gf, "cut test"); err != nil {
		t.Fatalf("commitExcise: %v", err)
	}
	after, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(after), `"uuid":"u-0003"`) {
		t.Error("cut did not remove u-0003")
	}
	if !strings.Contains(string(after), `"uuid":"u-appended"`) {
		t.Error("turn appended before load was not preserved")
	}
	if len(snapshotFiles(t, home)) != 1 {
		t.Errorf("snapshots = %v, want one snapshot", snapshotFiles(t, home))
	}
}

// Replacing the file with same-size, same-mtime content (new inode) must also
// be detected, not just a size-changing append.
func TestCommitAbortsOnSameSizeFileReplacement(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	src := copySimpleFixture(t)
	s, err := session.LoadAuto(src)
	if err != nil {
		t.Fatalf("LoadAuto: %v", err)
	}
	orig, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	modified := strings.Replace(string(orig), "sunlight", "sunlighx", 1)
	if modified == string(orig) {
		t.Fatal("fixture modification did not change any bytes")
	}
	tmp := src + ".replacement"
	if err := os.WriteFile(tmp, []byte(modified), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(tmp, fi.ModTime(), fi.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, src); err != nil {
		t.Fatal(err)
	}

	gf := &globalFlags{yes: true, force: true}
	err = commitExcise(s, map[string]bool{"u-0003": true}, gf, "cut test")
	if err == nil || !strings.Contains(err.Error(), "changed on disk") {
		t.Fatalf("commitExcise error = %v; want a disk-change error", err)
	}
	after, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != modified {
		t.Error("aborted commit modified the session file")
	}
	if snaps := snapshotFiles(t, home); len(snaps) != 0 {
		t.Errorf("aborted commit created snapshot(s): %v", snaps)
	}
	if _, err := os.Stat(filepath.Join(home, ".excise", "edit_log.jsonl")); err == nil {
		t.Error("aborted commit wrote an edit-log entry")
	}
}

// A normal unmodified session still commits as before.
func TestCommitUnmodifiedSessionStillWorks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	src := copySimpleFixture(t)
	s, err := session.LoadAuto(src)
	if err != nil {
		t.Fatalf("LoadAuto: %v", err)
	}
	gf := &globalFlags{yes: true, force: true}
	if err := commitExcise(s, map[string]bool{"u-0003": true}, gf, "cut test"); err != nil {
		t.Fatalf("commitExcise: %v", err)
	}
	if len(snapshotFiles(t, home)) != 1 {
		t.Errorf("snapshots = %v, want one snapshot", snapshotFiles(t, home))
	}
}
