package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestHomeDirWarnsWhenTheHomeFolderIsUnknown(t *testing.T) {
	t.Setenv("HOME", "")
	buf := &bytes.Buffer{}
	if got := homeDir(slog.New(slog.NewTextHandler(buf, nil))); got != "" {
		t.Errorf("homeDir = %q, want empty", got)
	}
	if !strings.Contains(buf.String(), "cannot find the home folder") {
		t.Errorf("no warning in log:\n%s", buf.String())
	}
}

func TestHomeDirReturnsTheHomeFolder(t *testing.T) {
	t.Setenv("HOME", "/some/home")
	if got := homeDir(slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))); got != "/some/home" {
		t.Errorf("homeDir = %q", got)
	}
}
