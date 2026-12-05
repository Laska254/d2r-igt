package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/Laska254/d2r-igt/internal/capture"
)

// terminalHelperEnv names what TestTerminalHelper does when it runs as the
// helper process of the terminal tests.
const terminalHelperEnv = "D2R_IGT_TERMINAL_HELPER"

// TestTerminalHelper is not a test: inTerminal runs it in a process whose
// stdout and stderr are a terminal.
func TestTerminalHelper(t *testing.T) {
	switch os.Getenv(terminalHelperEnv) {
	case "":
		t.Skip("the helper process of the terminal tests; it runs only under script(1)")
	case "qrout":
		fmt.Fprintf(os.Stdout, "qrOut(stderr) is stderr: %v\n", qrOut(os.Stderr) == io.Writer(os.Stderr))
	case "run":
		open := func(string) (capture.Window, error) { return nil, capture.ErrUnsupported }
		fmt.Fprintf(os.Stdout, "exit code %d\n", runWith(phoneRunArgs, io.Discard, os.Stderr, open))
	}
}

// inTerminal runs TestTerminalHelper doing mode on a terminal, through
// script(1), and returns what the terminal showed (its \r\n as \n).
func inTerminal(t *testing.T, mode string) string {
	t.Helper()
	script, err := exec.LookPath("script")
	if err != nil {
		t.Skip("script(1) from util-linux is needed for a terminal")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*waitTimeout)
	defer cancel()
	quoted := "'" + strings.ReplaceAll(os.Args[0], "'", `'\''`) + "'"
	command := exec.CommandContext(ctx, script, "-qec", quoted+" -test.run='^TestTerminalHelper$' -test.count=1", "/dev/null")
	command.Env = append(os.Environ(), terminalHelperEnv+"="+mode)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("helper on a terminal: %v; output:\n%s", err, output)
	}
	return strings.ReplaceAll(string(output), "\r\n", "\n")
}

func TestQROutIsStderrOnATerminal(t *testing.T) {
	output := inTerminal(t, "qrout")
	if !strings.Contains(output, "qrOut(stderr) is stderr: true") {
		t.Errorf("qrOut(stderr) on a terminal is not stderr; helper output:\n%s", output)
	}
}

// Started from a terminal, d2r-igt draws the QR code of its link there, under
// the log line with the link.
func TestRunDrawsTheQRCodeOnATerminal(t *testing.T) {
	runEnv(t)
	output := inTerminal(t, "run")
	if !strings.Contains(output, "exit code 1") {
		t.Fatalf("run did not end as capture unsupported; output:\n%s", output)
	}
	log := &syncBuffer{}
	_, _ = log.Write([]byte(output))
	expectQRCodes(t, output, loggedURL(t, log, "127.0.0.1"))
}
