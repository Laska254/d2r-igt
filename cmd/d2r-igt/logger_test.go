package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// -log appends to an existing log file: the lines of earlier sessions stay.
func TestNewLoggerAppendsToAnExistingLogFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d2r-igt.log")
	const earlier = "an earlier session's line\n"
	if err := os.WriteFile(path, []byte(earlier), 0o644); err != nil {
		t.Fatal(err)
	}

	log, _, closeLog, err := newLogger(path, false, io.Discard)
	if err != nil {
		t.Fatalf("newLogger: %v", err)
	}
	log.Info("this session's line")
	if err := closeLog(); err != nil {
		t.Fatalf("closeLog: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), earlier) || !strings.Contains(string(data), "this session's line") {
		t.Errorf("log file holds %q, want the earlier line followed by the new one", data)
	}
}

// A log file that fails to close is reported on stderr.
func TestReportCloseSaysWhenTheLogFailsToClose(t *testing.T) {
	var stderr bytes.Buffer
	reportClose(func() error { return errors.New("disk full") }, &stderr)
	if !strings.Contains(stderr.String(), "disk full") {
		t.Errorf("stderr is %q, want it to name the error", stderr.String())
	}

	stderr.Reset()
	reportClose(func() error { return nil }, &stderr)
	if stderr.Len() != 0 {
		t.Errorf("stderr is %q after a clean close, want nothing", stderr.String())
	}
}
