package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseFlagsReadsSavesAsGiven(t *testing.T) {
	list := strings.Join([]string{"/a", "/b c"}, string(os.PathListSeparator))
	cfg, err := parseFlags([]string{"-saves", list}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("parseFlags error = %v", err)
	}
	if cfg.saves != list {
		t.Errorf("saves = %q, want %q", cfg.saves, list)
	}
}

func TestParseFlagsHelpListsSaves(t *testing.T) {
	var stderr bytes.Buffer
	_, _ = parseFlags([]string{"-h"}, &stderr)
	if !strings.Contains(stderr.String(), "-saves") {
		t.Errorf("usage does not list -saves:\n%s", stderr.String())
	}
}

func TestSaveDirsSplitsSavesLikePath(t *testing.T) {
	sep := string(os.PathListSeparator)
	cfg := config{saves: "/a" + sep + sep + "/b" + sep}
	got := cfg.saveDirs(t.TempDir())
	if want := []string{"/a", "/b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("saveDirs = %q, want %q", got, want)
	}
}

// -saves overrides: the folders found under home are not added.
func TestSaveDirsSavesOverridesFinding(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "Saved Games", "Diablo II Resurrected"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := config{saves: "/only"}.saveDirs(home)
	if want := []string{"/only"}; !reflect.DeepEqual(got, want) {
		t.Errorf("saveDirs = %q, want %q", got, want)
	}
}

func TestSaveDirsFindsFoldersWithoutSaves(t *testing.T) {
	home := t.TempDir()
	want := filepath.Join(home, "Saved Games", "Diablo II Resurrected")
	if err := os.MkdirAll(want, 0o755); err != nil {
		t.Fatal(err)
	}
	got := config{}.saveDirs(home)
	if !reflect.DeepEqual(got, []string{want}) {
		t.Errorf("saveDirs = %q, want [%q]", got, want)
	}
}
