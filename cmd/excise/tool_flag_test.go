package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func createCursorDBAt(t *testing.T, dbPath string, rows [][2]string) {
	t.Helper()
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skipf("sqlite3 CLI not available: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("CREATE TABLE cursorDiskKV (key TEXT PRIMARY KEY, value TEXT);\n")
	for _, r := range rows {
		b.WriteString("INSERT INTO cursorDiskKV (key, value) VALUES (")
		b.WriteString(sqliteQuote(r[0]))
		b.WriteString(", ")
		b.WriteString(sqliteQuote(r[1]))
		b.WriteString(");\n")
	}
	cmd := exec.Command("sqlite3", dbPath)
	cmd.Stdin = strings.NewReader(b.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 setup failed: %v\n%s", err, out)
	}
}

func sqliteQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func cursorBubbleRow(composer, bubbleID, text string) [2]string {
	return [2]string{
		"bubbleId:" + composer + ":" + bubbleID,
		`{"bubbleId":"` + bubbleID + `","type":1,"text":"` + text + `"}`,
	}
}

func runRootCapture(t *testing.T, args []string) (stdout, stderr string, err error) {
	t.Helper()
	outFile, err := os.CreateTemp(t.TempDir(), "stdout-*.txt")
	if err != nil {
		t.Fatal(err)
	}
	errFile, err := os.CreateTemp(t.TempDir(), "stderr-*.txt")
	if err != nil {
		t.Fatal(err)
	}
	origOut, origErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outFile, errFile
	root := newRootCmd()
	root.SetArgs(args)
	root.SilenceErrors = true
	root.SilenceUsage = true
	runErr := root.Execute()
	os.Stdout, os.Stderr = origOut, origErr
	if err := outFile.Close(); err != nil {
		t.Fatalf("close stdout capture: %v", err)
	}
	if err := errFile.Close(); err != nil {
		t.Fatalf("close stderr capture: %v", err)
	}
	outBytes, err := os.ReadFile(outFile.Name())
	if err != nil {
		t.Fatal(err)
	}
	errBytes, err := os.ReadFile(errFile.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(outBytes), string(errBytes), runErr
}

// fix-tool-cursor-discovery-and-validation: --tool must validate its value,
// make zero-arg discovery tool-aware, and reject format mismatches in forced
// loaders.
func TestToolFlagDiscoveryAndValidation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	// Isolated Claude session under HOME so zero-arg discovery can find it.
	claudeData, err := os.ReadFile(filepath.Join("..", "..", "testdata", "claude_session_simple.jsonl"))
	if err != nil {
		t.Fatalf("read claude fixture: %v", err)
	}
	claudeHome := filepath.Join(home, ".claude", "projects", "p1", "sess-simple.jsonl")
	if err := os.MkdirAll(filepath.Dir(claudeHome), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claudeHome, claudeData, 0o644); err != nil {
		t.Fatal(err)
	}

	// Isolated Cursor state.vscdb at the documented macOS default path.
	cursorDB := filepath.Join(home, "Library", "Application Support", "Cursor", "User", "globalStorage", "state.vscdb")
	createCursorDBAt(t, cursorDB, [][2]string{
		cursorBubbleRow("cursor-comp", "cb-1", "cursor turn one"),
		cursorBubbleRow("cursor-comp", "cb-2", "cursor turn two"),
	})

	repoClaude := filepath.Join("..", "..", "testdata", "claude_session_simple.jsonl")

	// 1. Zero-arg --tool cursor loads the Cursor DB, not the Claude session.
	out, stderr, err := runRootCapture(t, []string{"list", "--tool", "cursor"})
	if err != nil {
		t.Fatalf("list --tool cursor: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(out, "session: cursor-comp (cursor)") {
		t.Errorf("list --tool cursor did not load the Cursor DB; stdout:\n%s", out)
	}
	if strings.Contains(out, "sess-simple") {
		t.Errorf("list --tool cursor loaded the Claude session instead; stdout:\n%s", out)
	}

	// 2. Forced Cursor loader rejects a Claude JSONL.
	_, _, err = runRootCapture(t, []string{"list", "--tool", "cursor", repoClaude})
	if err == nil {
		t.Fatal("list --tool cursor on a Claude JSONL succeeded; want format mismatch error")
	}
	if !strings.Contains(err.Error(), "format mismatch") {
		t.Errorf("error = %v; want format mismatch", err)
	}

	// 3. Unknown --tool value is rejected.
	_, _, err = runRootCapture(t, []string{"list", "--tool", "bogus", repoClaude})
	if err == nil {
		t.Fatal("list --tool bogus succeeded; want invalid tool error")
	}
	if !strings.Contains(err.Error(), "invalid --tool") {
		t.Errorf("error = %v; want invalid --tool error", err)
	}

	// 4. Controls: auto and --tool claude still parse the Claude fixture, and
	// --tool cursor on the real DB still works.
	out, stderr, err = runRootCapture(t, []string{"list", repoClaude})
	if err != nil {
		t.Fatalf("list (auto): %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(out, "(claude)") {
		t.Errorf("auto list did not load Claude fixture; stdout:\n%s", out)
	}
	out, stderr, err = runRootCapture(t, []string{"list", "--tool", "claude", repoClaude})
	if err != nil {
		t.Fatalf("list --tool claude: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(out, "(claude)") {
		t.Errorf("--tool claude did not load Claude fixture; stdout:\n%s", out)
	}
	out, stderr, err = runRootCapture(t, []string{"list", "--tool", "cursor", cursorDB})
	if err != nil {
		t.Fatalf("list --tool cursor <db>: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(out, "session: cursor-comp (cursor)") {
		t.Errorf("--tool cursor <db> did not load cursor DB; stdout:\n%s", out)
	}
}
