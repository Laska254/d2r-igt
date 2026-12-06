package saves

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// linkedFolder returns a link to an empty folder, so that swapIn can make
// several files appear in one listing.
func linkedFolder(t *testing.T) string {
	t.Helper()
	link := filepath.Join(t.TempDir(), "Saves")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	return link
}

func TestWatcherReportsTwoOnlineCharactersAppearingAtOnce(t *testing.T) {
	link := linkedFolder(t)
	got := startWatcher(t, link, quiet())
	got.sync(t, link)
	swapIn(t, link, "Alpha111.ctlo", "Beta222.ctlo")
	got.waitFor(t, "Alpha", "Beta")
	got.expect(t, "Alpha", "Beta")
}

// Three is already a batch: nothing is reported, and the log says why, once.
func TestWatcherTakesThreeOnlineCharactersForABatch(t *testing.T) {
	link := linkedFolder(t)
	buf := &syncBuf{}
	got := startWatcher(t, link, slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	got.sync(t, link)
	swapIn(t, link, "Alpha111.ctlo", "Beta222.ctlo", "Gamma333.ctlo")
	got.sync(t, link)
	got.expect(t)

	const message = "Online Characters appeared at once: not a creation"
	logged := buf.String()
	if n := strings.Count(logged, message); n != 1 {
		t.Fatalf("logged the batch %d times, want 1; log:\n%s", n, logged)
	}
	for _, want := range []string{"level=DEBUG", "count=3", "dir=" + link} {
		if !strings.Contains(logged, want) {
			t.Errorf("log lacks %q:\n%s", want, logged)
		}
	}
}
