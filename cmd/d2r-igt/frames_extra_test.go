package main

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Laska254/d2r-igt/internal/detect"
)

var errDiskFull = errors.New("disk full")

// fullDisk is a checksFile that cannot be written.
type fullDisk struct{ closed bool }

func (disk *fullDisk) Write([]byte) (int, error) { return 0, errDiskFull }

func (disk *fullDisk) Close() error {
	disk.closed = true
	return nil
}

func TestStartFrameDumpDropsChecksWhenTheHeaderFails(t *testing.T) {
	disk := &fullDisk{}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, checksFile), "")
	dump, err := startFrameDump(dir, disk)
	if dump != nil || !errors.Is(err, errDiskFull) || !strings.Contains(err.Error(), dir) {
		t.Errorf("startFrameDump = %v, %v, want no dump and the write error naming the folder", dump, err)
	}
	if !disk.closed {
		t.Error("checks.csv was left open")
	}
	if _, err := os.Stat(filepath.Join(dir, checksFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("checks.csv stat error = %v, want it removed", err)
	}
}

func TestFrameDumpAddReportsAnUnwritableList(t *testing.T) {
	dump, err := newFrameDump(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := dump.Close(); err != nil {
		t.Fatal(err)
	}
	frame := &logicalFrame{width: 1, height: 1, red: []uint8{7}}
	err = dump.add(3, time.Now(), frame, detect.Playing)
	if err == nil || !strings.Contains(err.Error(), "Check 3") {
		t.Errorf("add error = %v, want one naming Check 3", err)
	}
}

func TestEncodeFrameReportsAFailedWriteAndCloses(t *testing.T) {
	disk := &fullDisk{}
	err := encodeFrame(disk, &logicalFrame{width: 1, height: 1, red: []uint8{7}})
	if !errors.Is(err, errDiskFull) {
		t.Errorf("encodeFrame error = %v, want the write error", err)
	}
	if !disk.closed {
		t.Error("the frame file was left open")
	}
}

func TestCloseFrameDumpLogsAFailedClose(t *testing.T) {
	dump, err := newFrameDump(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	buffer := &syncBuffer{}
	log := slog.New(slog.NewTextHandler(buffer, nil))
	closeFrameDump(log, dump)
	if got := buffer.String(); got != "" {
		t.Errorf("a good close logged %q, want nothing", got)
	}
	closeFrameDump(log, dump)
	if buffer.count("level=WARN") != 1 || buffer.count("cannot close the recording of Checks") != 1 {
		t.Errorf("a failed close logged %q, want one warning", buffer.String())
	}
}

func TestReplayDumpRejectsAnEndlessLine(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, checksFile), checksHeader+"\n"+strings.Repeat("1", 1<<20))
	err := replayDump(dir, func(dumpedCheck, detect.Screen) {})
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("replayDump error = %v, want one naming line 2", err)
	}
}
