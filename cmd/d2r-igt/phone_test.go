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

// keptToken returns the Phone View's token kept under configHome.
func keptToken(t *testing.T, configHome string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(configHome, "d2r-igt", "phone-token"))
	if err != nil {
		t.Fatalf("token file: %v", err)
	}
	return strings.TrimSpace(string(data))
}

func TestNewPhoneViewWiresTheTokenOBSAndTheSource(t *testing.T) {
	configHome := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := testConfig()
	cfg.obsSource = "My Timer"
	view, err := newPhoneView(log, cfg, configHome)
	if err != nil || view == nil {
		t.Fatalf("newPhoneView = %v, %v, want a View", view, err)
	}
	if token := keptToken(t, configHome); view.Token != token || token == "" {
		t.Errorf("Token = %q, want the kept token %q", view.Token, token)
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

	again, err := newPhoneView(log, cfg, configHome)
	if err != nil || again == nil || again.Token != view.Token {
		t.Errorf("second newPhoneView = %v, %v, want the same token %q", again, err, view.Token)
	}
}

func TestNewPhoneViewFailsWhenTheTokenCannotBeKept(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	view, err := newPhoneView(slog.New(slog.NewTextHandler(io.Discard, nil)), testConfig(), file)
	if err == nil || view != nil {
		t.Errorf("newPhoneView = %v, %v, want an error", view, err)
	}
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

// loggedURL returns the Phone View URL with host in the log, which must be
// on an info line naming the Phone View.
func loggedURL(t *testing.T, log *syncBuffer, host, token string) string {
	t.Helper()
	pattern := regexp.MustCompile(`http://` + regexp.QuoteMeta(host) + `:\d+/` + regexp.QuoteMeta(token) + `/`)
	for _, line := range strings.Split(log.String(), "\n") {
		if url := pattern.FindString(line); url != "" {
			if !strings.Contains(line, "level=INFO") || !strings.Contains(line, "Phone View") {
				t.Errorf("URL logged on %q, want an info line naming the Phone View", line)
			}
			return url
		}
	}
	t.Fatalf("no Phone View URL for %s in the log:\n%s", host, log.String())
	return ""
}

func TestStartPhoneViewIsOffWithoutAnAddress(t *testing.T) {
	configHome := phoneEnv(t)
	log := &syncBuffer{}
	called := false
	wait, err := startPhoneView(context.Background(), slog.New(slog.NewTextHandler(log, nil)), testConfig(), func() ([]net.Addr, error) {
		called = true
		return nil, nil
	})
	if err != nil || wait == nil {
		t.Fatalf("startPhoneView = %v, want a wait function and no error", err)
	}
	wait()
	if _, err := os.Stat(filepath.Join(configHome, "d2r-igt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a token was kept although the Phone View is off: %v", err)
	}
	if called || log.String() != "" {
		t.Errorf("interfaces read %v, log %q: want nothing when the Phone View is off", called, log.String())
	}
}

func TestStartPhoneViewServesUntilCancelled(t *testing.T) {
	configHome := phoneEnv(t)
	log := &syncBuffer{}
	cfg := testConfig()
	cfg.phone = "127.0.0.1:0"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wait, err := startPhoneView(ctx, slog.New(slog.NewTextHandler(log, nil)), cfg, lanAddrs("192.168.77.5/24"))
	if err != nil || wait == nil {
		t.Fatalf("startPhoneView: %v", err)
	}
	token := keptToken(t, configHome)
	url := loggedURL(t, log, "127.0.0.1", token)

	if code, body, err := phoneGet(url); err != nil || code != http.StatusOK || !strings.Contains(body, "frame.jpg") {
		t.Errorf("page = %d, %v, want 200 and the page", code, err)
	}
	// OBS is read from the user's config folder: its server is off there.
	if code, body, err := phoneGet(url + "frame.jpg"); err != nil || code != http.StatusServiceUnavailable || !strings.Contains(body, "WebSocket server is off") {
		t.Errorf("frame = %d %q, %v, want 503 saying OBS's WebSocket server is off", code, body, err)
	}
	if code, _, err := phoneGet(strings.Replace(url, token, "wrong", 1)); err != nil || code != http.StatusNotFound {
		t.Errorf("wrong token = %d, %v, want 404", code, err)
	}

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

func TestStartPhoneViewLogsTheLANAddresses(t *testing.T) {
	configHome := phoneEnv(t)
	log := &syncBuffer{}
	cfg := testConfig()
	cfg.phone = ":0"
	ctx, cancel := context.WithCancel(context.Background())
	wait, err := startPhoneView(ctx, slog.New(slog.NewTextHandler(log, nil)), cfg, lanAddrs("127.0.0.1/8", "192.168.77.5/24", "10.1.2.3/8"))
	if err != nil {
		t.Fatalf("startPhoneView: %v", err)
	}
	defer func() {
		cancel()
		wait()
	}()
	token := keptToken(t, configHome)
	first := loggedURL(t, log, "192.168.77.5", token)
	loggedURL(t, log, "10.1.2.3", token)
	if strings.Contains(log.String(), "http://127.0.0.1:") {
		t.Errorf("loopback logged as a phone address:\n%s", log.String())
	}
	port := regexp.MustCompile(`:(\d+)/`).FindStringSubmatch(first)[1]
	if code, _, err := phoneGet("http://127.0.0.1:" + port + "/" + token + "/"); err != nil || code != http.StatusOK {
		t.Errorf("page on every address = %d, %v, want 200", code, err)
	}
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
			configHome := phoneEnv(t)
			log := &syncBuffer{}
			cfg := testConfig()
			cfg.phone = ":0"
			ctx, cancel := context.WithCancel(context.Background())
			wait, err := startPhoneView(ctx, slog.New(slog.NewTextHandler(log, nil)), cfg, test.interfaces)
			if err != nil {
				t.Fatalf("startPhoneView: %v", err)
			}
			defer func() {
				cancel()
				wait()
			}()
			path := "/" + keptToken(t, configHome) + "/"
			warnings := 0
			for _, line := range strings.Split(log.String(), "\n") {
				if strings.Contains(line, "level=WARN") && strings.Contains(line, path) && strings.Contains(line, test.want) {
					warnings++
				}
			}
			if warnings != 1 {
				t.Errorf("want one warning with the page's path %s and %q, log:\n%s", path, test.want, log.String())
			}
		})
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
		{"token cannot be kept", func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "file")
			if err := os.WriteFile(file, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("XDG_CONFIG_HOME", file)
		}, "127.0.0.1:0", []string{"Phone View"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.setup(t)
			cfg := testConfig()
			cfg.phone = test.addr
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			wait, err := startPhoneView(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), cfg, lanAddrs())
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
// before it returns.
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
		code <- runWith([]string{"-phone", "127.0.0.1:0", "-lso", "", "-livesplit", "", "-state", "", "-autostart=false"}, &syncBuffer{}, stderr, open)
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
	token := keptToken(t, configHome)
	// loggedURL fails unless the log has the URL with the kept token on an
	// info line naming the Phone View.
	url := loggedURL(t, stderr, "127.0.0.1", token)
	if status, _, err := phoneGet(url); err != nil || status != http.StatusOK {
		t.Errorf("page while run watches = %d, %v, want 200", status, err)
	}
	if got := finish(); got != 1 {
		t.Errorf("exit code = %d, want 1 (capture unsupported)", got)
	}
	if _, _, err := phoneGet(url); err == nil {
		t.Error("the Phone View still answers after run returned")
	}
}
