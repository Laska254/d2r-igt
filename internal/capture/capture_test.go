package capture

import (
	"errors"
	"os"
	"os/exec"
	"testing"
)

// The package builds on every OS d2r-igt ships for. Outside Linux, Open
// says capture is not implemented there yet.
func TestBuildsForWindowsAndDarwin(t *testing.T) {
	gotool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("the go command is not on PATH")
	}
	for _, goos := range []string{"windows", "darwin"} {
		t.Run(goos, func(t *testing.T) {
			build := exec.Command(gotool, "vet", ".")
			build.Env = append(os.Environ(), "GOOS="+goos, "GOARCH=amd64", "CGO_ENABLED=0")
			if out, err := build.CombinedOutput(); err != nil {
				t.Errorf("GOOS=%s go vet: %v\n%s", goos, err, out)
			}
		})
	}
}

// ErrUnsupported is a distinct sentinel from ErrNotFound, so a loop can
// retry the one and stop on the other.
func TestErrUnsupportedIsNotErrNotFound(t *testing.T) {
	if ErrUnsupported == nil || errors.Is(ErrUnsupported, ErrNotFound) || errors.Is(ErrNotFound, ErrUnsupported) {
		t.Error("ErrUnsupported must be a non-nil error distinct from ErrNotFound")
	}
	if ErrUnsupported != nil && ErrUnsupported.Error() == "" {
		t.Error("ErrUnsupported has no text")
	}
}
