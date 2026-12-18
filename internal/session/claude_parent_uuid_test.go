package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFixtureCopy(t *testing.T, fixture string) string {
	t.Helper()
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatalf("read fixture %s: %v", fixture, err)
	}
	path := filepath.Join(t.TempDir(), filepath.Base(fixture))
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write fixture copy: %v", err)
	}
	return path
}

func writeExcision(t *testing.T, path string, seeds map[string]bool) []Turn {
	t.Helper()
	s, err := (&ClaudeLoader{}).Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	s.Turns = Excise(s.Turns, seeds)
	if err := (&ClaudeWriter{}).Write(s); err != nil {
		t.Fatalf("Write: %v", err)
	}
	out, err := (&ClaudeLoader{}).Load(path)
	if err != nil {
		t.Fatalf("reload after write: %v", err)
	}
	return out.Turns
}

// fix-claude-cut-rewrites-parent-uuid: cutting an interior Claude turn used to
// leave its surviving child pointing at the removed uuid. The surviving child
// must link to the nearest surviving ancestor, and no surviving parentUuid may
// reference a removed turn.
func TestClaudeInteriorCutRewritesParentUUID(t *testing.T) {
	path := writeFixtureCopy(t, fixtureSimple)
	surviving := writeExcision(t, path, map[string]bool{"a-0001": true})

	byID := map[string]Turn{}
	for _, turn := range surviving {
		byID[turn.ID] = turn
	}
	if _, ok := byID["a-0001"]; ok {
		t.Fatal("a-0001 should have been removed")
	}
	child, ok := byID["u-0002"]
	if !ok {
		t.Fatal("u-0002 should survive")
	}
	if child.ParentID != "u-0001" {
		t.Errorf("u-0002 parentUuid = %q, want nearest surviving ancestor u-0001", child.ParentID)
	}
	for _, turn := range surviving {
		if turn.ParentID == "a-0001" {
			t.Errorf("surviving turn %s still references removed uuid a-0001", turn.ID)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"parentUuid":"u-0001"`) {
		t.Errorf("emitted line did not rewrite u-0002 parentUuid; got:\n%s", raw)
	}
}

// Cutting a-100 pulls in its paired tool_result u-101; the next surviving
// turn a-101 must skip both removed ids and land on u-100.
func TestClaudeInteriorCutWithToolsRewritesPastClosure(t *testing.T) {
	path := writeFixtureCopy(t, fixtureTools)
	surviving := writeExcision(t, path, map[string]bool{"a-100": true})

	byID := map[string]Turn{}
	for _, turn := range surviving {
		byID[turn.ID] = turn
	}
	if _, ok := byID["a-100"]; ok {
		t.Fatal("a-100 should be removed")
	}
	if _, ok := byID["u-101"]; ok {
		t.Fatal("u-101 should be removed by dependency closure")
	}
	child, ok := byID["a-101"]
	if !ok {
		t.Fatal("a-101 should survive")
	}
	if child.ParentID == "u-101" || child.ParentID == "a-100" {
		t.Errorf("a-101 parentUuid = %q, still references a removed uuid", child.ParentID)
	}
	if child.ParentID != "u-100" {
		t.Errorf("a-101 parentUuid = %q, want nearest surviving ancestor u-100", child.ParentID)
	}
}

// Cutting a leaf turn must not rewrite any surviving record: leaf-cut output
// stays byte-identical to the untouched prefix.
func TestClaudeLeafCutByteIdentical(t *testing.T) {
	path := writeFixtureCopy(t, fixtureSimple)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	origLines := strings.Split(strings.TrimRight(string(original), "\n"), "\n")
	if len(origLines) < 2 {
		t.Fatalf("unexpected fixture shape: %d lines", len(origLines))
	}
	writeExcision(t, path, map[string]bool{"u-0003": true})

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join(origLines[:len(origLines)-1], "\n") + "\n"
	if string(after) != want {
		t.Errorf("leaf cut changed surviving bytes:\n got: %q\nwant: %q", after, want)
	}
}

// Chained removed ancestors walk all the way to the nearest survivor.
func TestClaudeRemovedChainResolvesToSurvivor(t *testing.T) {
	path := writeFixtureCopy(t, fixtureSimple)
	surviving := writeExcision(t, path, map[string]bool{"a-0001": true, "u-0002": true})
	for _, turn := range surviving {
		if turn.ID == "a-0002" {
			if turn.ParentID != "u-0001" {
				t.Errorf("a-0002 parentUuid = %q, want u-0001 (walked past u-0002 and a-0001)", turn.ParentID)
			}
			return
		}
	}
	t.Fatal("a-0002 should survive")
}

// Preserved verbatim rows (parseable noise rows without a uuid) must not have
// their parentUuid rewritten even when they happen to carry one.
func TestClaudeNoiseRowParentUUIDPreservedVerbatim(t *testing.T) {
	path := writeFixtureCopy(t, fixtureSimple)
	noise := `{"type":"queue-operation","parentUuid":"a-0001","note":"noise"}`
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(noise + "\n"); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	writeExcision(t, path, map[string]bool{"a-0001": true})
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(after), noise) {
		t.Errorf("noise row was rewritten instead of preserved verbatim:\n%s", after)
	}
}

// A parentUuid-shaped key nested inside message/tool input must stay
// byte-verbatim; only the top-level parentUuid field is rewritten.
func TestClaudeNestedParentUUIDIsNotRewritten(t *testing.T) {
	path := writeFixtureCopy(t, fixtureSimple)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(original), "\n"), "\n")
	nested := `{"type":"user","uuid":"u-0002","sessionId":"sess-simple","timestamp":"2026-05-18T10:00:30.000Z","message":{"role":"user","content":[{"type":"tool_use","id":"toolu_nested","name":"Edit","input":{"parentUuid":"nested-keep","text":"keep me"}}]},"parentUuid":"a-0001"}`
	lines[2] = nested
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	surviving := writeExcision(t, path, map[string]bool{"a-0001": true})
	for _, turn := range surviving {
		if turn.ID == "u-0002" {
			if turn.ParentID != "u-0001" {
				t.Errorf("u-0002 parentUuid = %q, want surviving ancestor u-0001", turn.ParentID)
			}
		}
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(after), `"input":{"parentUuid":"nested-keep","text":"keep me"}`) {
		t.Errorf("nested parentUuid payload was modified:\n%s", after)
	}
	if !strings.Contains(string(after), `"parentUuid":"u-0001"`) {
		t.Errorf("top-level parentUuid was not rewritten:\n%s", after)
	}
}

// When no ancestor survives, the rewritten parentUuid is null.
func TestClaudeNoSurvivingAncestorWritesNull(t *testing.T) {
	path := writeFixtureCopy(t, fixtureSimple)
	surviving := writeExcision(t, path, map[string]bool{"u-0001": true, "a-0001": true})
	for _, turn := range surviving {
		if turn.ID == "u-0002" {
			if turn.ParentID != "" {
				t.Errorf("u-0002 parentUuid = %q, want null when no ancestor survives", turn.ParentID)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var found bool
			for _, line := range strings.Split(string(raw), "\n") {
				if strings.Contains(line, `"uuid":"u-0002"`) {
					found = true
					if !strings.Contains(line, `"parentUuid":null`) {
						t.Errorf("u-0002 line should carry parentUuid null; got: %s", line)
					}
				}
			}
			if !found {
				t.Error("u-0002 line not found in written output")
			}
			return
		}
	}
	t.Fatal("u-0002 should survive")
}
