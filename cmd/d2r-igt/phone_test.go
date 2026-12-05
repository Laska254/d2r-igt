package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Laska254/d2r-igt/internal/capture"
	"github.com/Laska254/d2r-igt/internal/obsws"
	"github.com/Laska254/d2r-igt/internal/phone"
)

// --- flags ---

func TestParseFlagsPhoneViewIsOffByDefault(t *testing.T) {
	cfg, err := parseFlags(nil, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.phone != "" || cfg.obsSource != "" {
		t.Errorf("phone, obsSource = %q, %q, want both empty (the Phone View is off)", cfg.phone, cfg.obsSource)
	}
}

func TestParseFlagsReadsThePhoneViewFlags(t *testing.T) {
	cfg, err := parseFlags([]string{"-phone", ":16841", "-obs-source", "My Timer"}, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags: %v", err)
	}
	if cfg.phone != ":16841" || cfg.obsSource != "My Timer" {
		t.Errorf("phone, obsSource = %q, %q, want :16841, My Timer", cfg.phone, cfg.obsSource)
	}
	cfg, _, err = parseLaunchFlags([]string{"-phone", ":16841", "-obs-source", "My Timer", "game"}, io.Discard)
	if err != nil {
		t.Fatalf("parseLaunchFlags: %v", err)
	}
	if cfg.phone != ":16841" || cfg.obsSource != "My Timer" {
		t.Errorf("launch phone, obsSource = %q, %q, want :16841, My Timer", cfg.phone, cfg.obsSource)
	}
}

func TestHelpDescribesThePhoneViewFlags(t *testing.T) {
	var stderr bytes.Buffer
	if _, err := parseFlags([]string{"-h"}, &stderr); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("parseFlags(-h) = %v, want flag.ErrHelp", err)
	}
	help := stderr.String()
	for _, want := range []string{"-phone", "Phone View", "-obs-source"} {
		if !strings.Contains(help, want) {
			t.Errorf("help lacks %q:\n%s", want, help)
		}
	}
}

// --- newPhoneView ---

// writeOBSConfig writes OBS's obs-websocket settings under configHome.
func writeOBSConfig(t *testing.T, configHome, content string) {
	t.Helper()
	dir := filepath.Join(configHome, "obs-studio", "plugin_config", "obs-websocket")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// noTokenKept fails when d2r-igt made its config folder under configHome:
// the Phone View keeps no token.
func noTokenKept(t *testing.T, configHome string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(configHome, "d2r-igt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("d2r-igt's config folder exists (%v): the Phone View keeps no token", err)
	}
}

func TestNewPhoneViewWiresOBSAndTheSource(t *testing.T) {
	configHome := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := testConfig()
	cfg.obsSource = "My Timer"
	view := newPhoneView(log, cfg, configHome)
	if view == nil {
		t.Fatal("newPhoneView = nil, want a View")
	}
	if view.Source != "My Timer" {
		t.Errorf("Source = %q, want My Timer", view.Source)
	}
	if view.Log != log {
		t.Error("Log is not the logger given")
	}
	if view.Settings == nil {
		t.Fatal("Settings is nil")
	}
	// Settings are read on every call, so OBS can be set up after d2r-igt
	// started.
	if _, err := view.Settings(); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Settings without an OBS config = %v, want os.ErrNotExist", err)
	}
	writeOBSConfig(t, configHome, `{"server_enabled":true,"server_port":4460,"auth_required":true,"server_password":"pw"}`)
	settings, err := view.Settings()
	want := obsws.Settings{URL: "ws://127.0.0.1:4460", Password: "pw", Enabled: true}
	if err != nil || settings != want {
		t.Errorf("Settings = %+v, %v, want %+v", settings, err, want)
	}
	noTokenKept(t, configHome)
}

// --- startPhoneView ---

// phoneEnv points the user's config folder at a new temporary folder with an
// OBS config whose WebSocket server is off, and returns the folder.
func phoneEnv(t *testing.T) string {
	t.Helper()
	configHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configHome)
	t.Setenv("HOME", t.TempDir())
	writeOBSConfig(t, configHome, `{"server_enabled":false,"server_port":1}`)
	return configHome
}

// lanAddrs returns fixed interface addresses for startPhoneView.
func lanAddrs(cidrs ...string) func() ([]net.Addr, error) {
	return func() ([]net.Addr, error) {
		var addrs []net.Addr
		for _, cidr := range cidrs {
			ip, network, err := net.ParseCIDR(cidr)
			if err != nil {
				return nil, err
			}
			network.IP = ip
			addrs = append(addrs, network)
		}
		return addrs, nil
	}
}

// phoneGet gets url and returns the status and body; err when nothing
// answers.
func phoneGet(url string) (int, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), waitTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, "", err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, "", err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	return response.StatusCode, string(body), err
}

// loggedURL returns the Phone View URL with host in the log, the short link
// http://<host>:<port>/, which must be on an info line naming the Phone View.
func loggedURL(t *testing.T, log *syncBuffer, host string) string {
	t.Helper()
	pattern := regexp.MustCompile(`http://` + regexp.QuoteMeta(host) + `:\d+/\S*`)
	for _, line := range strings.Split(log.String(), "\n") {
		if url := strings.Trim(pattern.FindString(line), `"`); url != "" {
			if !regexp.MustCompile(`^http://` + regexp.QuoteMeta(host) + `:\d+/$`).MatchString(url) {
				t.Errorf("logged URL %q, want the short link http://%s:<port>/", url, host)
			}
			if !strings.Contains(line, "level=INFO") || !strings.Contains(line, "Phone View") {
				t.Errorf("URL logged on %q, want an info line naming the Phone View", line)
			}
			return url
		}
	}
	t.Fatalf("no Phone View URL for %s in the log:\n%s", host, log.String())
	return ""
}

// --- QR codes ---

// expectedQR returns what phone.WriteQR draws for url.
func expectedQR(t *testing.T, url string) string {
	t.Helper()
	var drawing bytes.Buffer
	if err := phone.WriteQR(&drawing, url); err != nil {
		t.Fatalf("phone.WriteQR(%q): %v", url, err)
	}
	if drawing.Len() == 0 {
		t.Fatalf("phone.WriteQR(%q) drew nothing", url)
	}
	return drawing.String()
}

// qrMarks are what a QR code drawing has and a log line never has.
var qrMarks = []string{"\x1b", "█", "▀", "▄"}

// expectQRCodes fails unless output holds, for each of urls, exactly the QR
// code phone.WriteQR draws for it, once, whole, starting on a new line after
// the log line with that url; and nothing else drawn.
func expectQRCodes(t *testing.T, output string, urls ...string) {
	t.Helper()
	rest := output
	for _, url := range urls {
		drawing := expectedQR(t, url)
		if got := strings.Count(output, drawing); got != 1 {
			t.Errorf("QR code of %s drawn %d times, want once; output:\n%s", url, got, output)
			continue
		}
		at := strings.Index(output, drawing)
		if at > 0 && output[at-1] != '\n' {
			t.Errorf("QR code of %s does not start on a new line: the first row is shifted; output:\n%s", url, output)
		}
		if logged := strings.Index(output, url); logged < 0 || logged > at {
			t.Errorf("QR code of %s is not after the log line with that link; output:\n%s", url, output)
		}
		rest = strings.Replace(rest, drawing, "", 1)
	}
	for _, mark := range qrMarks {
		if strings.Contains(rest, mark) {
			t.Errorf("output has %q outside the QR codes of %q:\n%s", mark, urls, rest)
		}
	}
}

// brokenWriter fails every write.
type brokenWriter struct{}

var errBrokenTerminal = errors.New("broken terminal")

func (brokenWriter) Write([]byte) (int, error) { return 0, errBrokenTerminal }

// --- startPhoneView ---

func TestStartPhoneViewIsOffWithoutAnAddress(t *testing.T) {
	configHome := phoneEnv(t)
	log := &syncBuffer{}
	qr := &syncBuffer{}
	called := false
	wait, err := startPhoneView(context.Background(), slog.New(slog.NewTextHandler(log, nil)), testConfig(), func() ([]net.Addr, error) {
		called = true
		return nil, nil
	}, qr)
	if err != nil || wait == nil {
		t.Fatalf("startPhoneView = %v, want a wait function and no error", err)
	}
	wait()
	noTokenKept(t, configHome)
	if called || log.String() != "" || qr.String() != "" {
		t.Errorf("interfaces read %v, log %q, QR %q: want nothing when the Phone View is off", called, log.String(), qr.String())
	}
}

func TestStartPhoneViewServesUntilCancelled(t *testing.T) {
	configHome := phoneEnv(t)
	log := &syncBuffer{}
	cfg := testConfig()
	cfg.phone = "127.0.0.1:0"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wait, err := startPhoneView(ctx, slog.New(slog.NewTextHandler(log, nil)), cfg, lanAddrs("192.168.77.5/24"), nil)
	if err != nil || wait == nil {
		t.Fatalf("startPhoneView: %v", err)
	}
	url := loggedURL(t, log, "127.0.0.1")

	if code, body, err := phoneGet(url); err != nil || code != http.StatusOK || !strings.Contains(body, "frame.jpg") {
		t.Errorf("page = %d, %v, want 200 and the page", code, err)
	}
	// OBS is read from the user's config folder: its server is off there.
	if code, body, err := phoneGet(url + "frame.jpg"); err != nil || code != http.StatusServiceUnavailable || !strings.Contains(body, "WebSocket server is off") {
		t.Errorf("frame = %d %q, %v, want 503 saying OBS's WebSocket server is off", code, body, err)
	}
	for _, path := range []string{"Tok3n_-abcdefghijklmnopqrstu/", "favicon.ico", "frame.jpg/"} {
		if code, _, err := phoneGet(url + path); err != nil || code != http.StatusNotFound {
			t.Errorf("/%s = %d, %v, want 404", path, code, err)
		}
	}
	noTokenKept(t, configHome)

	cancel()
	done := make(chan struct{})
	go func() {
		wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(waitTimeout):
		t.Fatal("wait did not return after ctx was done")
	}
	if _, _, err := phoneGet(url); err == nil {
		t.Error("the Phone View still answers after wait returned")
	}
}

// A token kept by an older d2r-igt is neither used nor an error, and is left
// as it is.
func TestStartPhoneViewIgnoresAnOldToken(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, path string)
	}{
		{"token file", func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte("oldtoken123\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"unreadable token file", func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte("oldtoken123\n"), 0o000); err != nil {
				t.Fatal(err)
			}
		}},
		{"folder in its place", func(t *testing.T, path string) {
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			configHome := phoneEnv(t)
			dir := filepath.Join(configHome, "d2r-igt")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "phone-token")
			test.setup(t, path)
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			log := &syncBuffer{}
			cfg := testConfig()
			cfg.phone = "127.0.0.1:0"
			ctx, cancel := context.WithCancel(context.Background())
			wait, err := startPhoneView(ctx, slog.New(slog.NewTextHandler(log, nil)), cfg, lanAddrs(), nil)
			if err != nil {
				t.Fatalf("startPhoneView with an old token: %v", err)
			}
			defer func() {
				cancel()
				wait()
			}()
			url := loggedURL(t, log, "127.0.0.1")
			if code, _, err := phoneGet(url); err != nil || code != http.StatusOK {
				t.Errorf("page = %d, %v, want 200", code, err)
			}
			if code, _, err := phoneGet(url + "oldtoken123/"); err != nil || code != http.StatusNotFound {
				t.Errorf("old token path = %d, %v, want 404", code, err)
			}
			after, err := os.Stat(path)
			if err != nil || after.Mode() != before.Mode() || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
				t.Errorf("old token changed: %v, %v -> %v", err, before.Mode(), after)
			}
			if strings.Contains(log.String(), "level=WARN") || strings.Contains(log.String(), "level=ERROR") {
				t.Errorf("an old token is not worth a warning:\n%s", log.String())
			}
		})
	}
}

func TestStartPhoneViewLogsTheLANAddresses(t *testing.T) {
	configHome := phoneEnv(t)
	log := &syncBuffer{}
	cfg := testConfig()
	cfg.phone = ":0"
	ctx, cancel := context.WithCancel(context.Background())
	wait, err := startPhoneView(ctx, slog.New(slog.NewTextHandler(log, nil)), cfg, lanAddrs("127.0.0.1/8", "192.168.77.5/24", "10.1.2.3/8"), nil)
	if err != nil {
		t.Fatalf("startPhoneView: %v", err)
	}
	defer func() {
		cancel()
		wait()
	}()
	first := loggedURL(t, log, "192.168.77.5")
	loggedURL(t, log, "10.1.2.3")
	if strings.Contains(log.String(), "http://127.0.0.1:") {
		t.Errorf("loopback logged as a phone address:\n%s", log.String())
	}
	port := regexp.MustCompile(`:(\d+)/`).FindStringSubmatch(first)[1]
	if code, _, err := phoneGet("http://127.0.0.1:" + port + "/"); err != nil || code != http.StatusOK {
		t.Errorf("page on every address = %d, %v, want 200", code, err)
	}
	noTokenKept(t, configHome)
}

func TestStartPhoneViewWarnsWithoutALANAddress(t *testing.T) {
	tests := []struct {
		name       string
		interfaces func() ([]net.Addr, error)
		want       string
	}{
		{"only loopback", lanAddrs("127.0.0.1/8"), ""},
		{"interfaces unknown", func() ([]net.Addr, error) { return nil, errors.New("no interfaces here") }, "no interfaces here"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			phoneEnv(t)
			log := &syncBuffer{}
			qr := &syncBuffer{}
			cfg := testConfig()
			cfg.phone = ":0"
			ctx, cancel := context.WithCancel(context.Background())
			wait, err := startPhoneView(ctx, slog.New(slog.NewTextHandler(log, nil)), cfg, test.interfaces, qr)
			if err != nil {
				t.Fatalf("startPhoneView: %v", err)
			}
			defer func() {
				cancel()
				wait()
			}()
			warnings := 0
			for _, line := range strings.Split(log.String(), "\n") {
				if strings.Contains(line, "level=WARN") && strings.Contains(line, "Phone View") && strings.Contains(line, test.want) {
					warnings++
				}
			}
			if warnings != 1 {
				t.Errorf("want one warning naming the Phone View and %q, log:\n%s", test.want, log.String())
			}
			if qr.String() != "" {
				t.Errorf("QR code drawn without a link: %q", qr.String())
			}
		})
	}
}

// The QR codes go to the same terminal as the log lines, drawn as they are:
// not as a log attribute, where the text format would quote and escape them.
func TestStartPhoneViewDrawsAQRCodeOfEachLink(t *testing.T) {
	tests := []struct {
		name       string
		listen     string
		interfaces func() ([]net.Addr, error)
		hosts      []string
	}{
		{"every address", ":0", lanAddrs("127.0.0.1/8", "192.168.77.5/24", "10.1.2.3/8"), []string{"192.168.77.5", "10.1.2.3"}},
		{"one address", "127.0.0.1:0", lanAddrs("192.168.77.5/24"), []string{"127.0.0.1"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			phoneEnv(t)
			terminal := &syncBuffer{}
			cfg := testConfig()
			cfg.phone = test.listen
			ctx, cancel := context.WithCancel(context.Background())
			wait, err := startPhoneView(ctx, slog.New(slog.NewTextHandler(terminal, nil)), cfg, test.interfaces, terminal)
			if err != nil {
				t.Fatalf("startPhoneView: %v", err)
			}
			defer func() {
				cancel()
				wait()
			}()
			var urls []string
			for _, host := range test.hosts {
				urls = append(urls, loggedURL(t, terminal, host))
			}
			expectQRCodes(t, terminal.String(), urls...)
		})
	}
}

// The QR code is a convenience: the Phone View serves without it.
func TestStartPhoneViewServesWhenTheQRCodeCannotBeDrawn(t *testing.T) {
	phoneEnv(t)
	log := &syncBuffer{}
	cfg := testConfig()
	cfg.phone = "127.0.0.1:0"
	ctx, cancel := context.WithCancel(context.Background())
	wait, err := startPhoneView(ctx, slog.New(slog.NewTextHandler(log, nil)), cfg, lanAddrs(), brokenWriter{})
	if err != nil {
		t.Fatalf("startPhoneView = %v, want it to serve without the QR code", err)
	}
	defer func() {
		cancel()
		wait()
	}()
	url := loggedURL(t, log, "127.0.0.1")
	if code, _, err := phoneGet(url); err != nil || code != http.StatusOK {
		t.Errorf("page = %d, %v, want 200", code, err)
	}
	warnings := 0
	for _, line := range strings.Split(log.String(), "\n") {
		if strings.Contains(line, "level=WARN") && strings.Contains(line, "QR code") && strings.Contains(line, errBrokenTerminal.Error()) {
			warnings++
		}
	}
	if warnings != 1 {
		t.Errorf("want one warning naming the QR code and %q, log:\n%s", errBrokenTerminal, log.String())
	}
}

func TestStartPhoneViewErrors(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	tests := []struct {
		name  string
		setup func(t *testing.T)
		addr  string
		want  []string
	}{
		{"address in use", func(t *testing.T) { phoneEnv(t) }, busy.Addr().String(), []string{"Phone View", busy.Addr().String()}},
		{"config folder unknown", func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("HOME", "")
		}, "127.0.0.1:0", []string{"Phone View"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.setup(t)
			cfg := testConfig()
			cfg.phone = test.addr
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			qr := &syncBuffer{}
			wait, err := startPhoneView(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), cfg, lanAddrs("192.168.77.5/24"), qr)
			if err == nil {
				cancel()
				if wait != nil {
					wait()
				}
				t.Fatal("startPhoneView succeeded, want an error")
			}
			for _, want := range test.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want it to name %q", err, want)
				}
			}
			if qr.String() != "" {
				t.Errorf("QR code drawn although the Phone View does not serve: %q", qr.String())
			}
		})
	}
}

// --- qrOut ---

// A log file, a pipe (a launcher's log) or /dev/null is no place for a QR
// code. A terminal is tested in phone_terminal_linux_test.go.
func TestQROutIsNilWithoutATerminal(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "d2r-igt.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer devNull.Close()
	tests := []struct {
		name string
		out  io.Writer
	}{
		{"buffer", &bytes.Buffer{}},
		{"log file", file},
		{"pipe", writer},
		{"/dev/null", devNull},
		{"nil", nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := qrOut(test.out); got != nil {
				t.Errorf("qrOut(%s) = %v, want nil", test.name, got)
			}
		})
	}
}

// --- run ---

// runEnv gives run temporary home, config and runtime folders.
func runEnv(t *testing.T) string {
	t.Helper()
	configHome := phoneEnv(t)
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	return configHome
}

// phoneRunArgs runs d2r-igt with only the Phone View, on a free port.
var phoneRunArgs = []string{"-phone", "127.0.0.1:0", "-lso", "", "-livesplit", "", "-state", "", "-autostart=false"}

func TestRunStopsWhenThePhoneViewCannotListen(t *testing.T) {
	runEnv(t)
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	open := func(string) (capture.Window, error) { return nil, capture.ErrUnsupported }
	var stdout, stderr bytes.Buffer
	code := runWith([]string{"-phone", busy.Addr().String(), "-lso", "", "-livesplit", "", "-state", "", "-autostart=false"}, &stdout, &stderr, open)
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "Phone View") || !strings.Contains(stderr.String(), busy.Addr().String()) {
		t.Errorf("stderr = %q, want the Phone View's listen error", stderr.String())
	}
	if strings.Contains(stderr.String(), "cannot watch the Game Window") {
		t.Errorf("stderr = %q: d2r-igt went on to watch the game", stderr.String())
	}
}

// run serves the Phone View while it watches the game, and stops serving
// before it returns. Its stderr here is no terminal, so no QR code.
func TestRunServesThePhoneViewWhileItRuns(t *testing.T) {
	configHome := runEnv(t)

	// open holds run in its loop until the test has seen the page.
	release := make(chan struct{})
	open := func(string) (capture.Window, error) {
		<-release
		return nil, capture.ErrUnsupported
	}
	stderr := &syncBuffer{}
	code := make(chan int, 1)
	go func() {
		// Port 0: the kernel picks a free port inside run's own listen, so
		// no other process can take it first; the log names the port.
		code <- runWith(phoneRunArgs, &syncBuffer{}, stderr, open)
	}()
	released := false
	finish := func() int {
		if !released {
			released = true
			close(release)
		}
		select {
		case got := <-code:
			return got
		case <-time.After(waitTimeout):
			t.Fatalf("runWith did not return; stderr:\n%s", stderr.String())
			return 0
		}
	}
	t.Cleanup(func() {
		if !released {
			finish()
		}
	})

	stderr.waitFor(t, "Phone View")
	url := loggedURL(t, stderr, "127.0.0.1")
	if status, _, err := phoneGet(url); err != nil || status != http.StatusOK {
		t.Errorf("page while run watches = %d, %v, want 200", status, err)
	}
	if got := finish(); got != 1 {
		t.Errorf("exit code = %d, want 1 (capture unsupported)", got)
	}
	if _, _, err := phoneGet(url); err == nil {
		t.Error("the Phone View still answers after run returned")
	}
	for _, mark := range qrMarks {
		if strings.Contains(stderr.String(), mark) {
			t.Errorf("stderr is no terminal, yet has %q of a QR code:\n%s", mark, stderr.String())
		}
	}
	noTokenKept(t, configHome)
}
