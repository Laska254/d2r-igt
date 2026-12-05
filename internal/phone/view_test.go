package phone

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Laska254/d2r-igt/internal/obsws"
)

// phoneAddr is the RemoteAddr of every request under test unless a test
// sets another: a phone on the home network.
const phoneAddr = "192.168.1.20:50000"

// phoneHost is the Host of every request under test unless a test sets
// another: the host of the logged link, as a phone sends it.
const phoneHost = "192.168.1.10:8080"

// waitTimeout bounds every wait for the View; it is never slept.
const waitTimeout = 5 * time.Second

const (
	pagePath  = "/"
	framePath = "/frame.jpg"
)

// fakeClock is the View's clock in the tests: time moves only on advance.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 4, 20, 0, 0, 0, time.UTC)}
}

func (clock *fakeClock) Now() time.Time {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	return clock.now
}

func (clock *fakeClock) advance(duration time.Duration) {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	clock.now = clock.now.Add(duration)
}

// syncLog is a log destination safe for concurrent writes.
type syncLog struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (log *syncLog) Write(data []byte) (int, error) {
	log.mu.Lock()
	defer log.mu.Unlock()
	return log.buffer.Write(data)
}

func (log *syncLog) String() string {
	log.mu.Lock()
	defer log.mu.Unlock()
	return log.buffer.String()
}

// lines returns the log lines containing every one of texts.
func (log *syncLog) lines(texts ...string) []string {
	var found []string
	for _, line := range strings.Split(log.String(), "\n") {
		matches := line != ""
		for _, text := range texts {
			matches = matches && strings.Contains(line, text)
		}
		if matches {
			found = append(found, line)
		}
	}
	return found
}

// newLogger logs at info level to out, as text.
func newLogger(out io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(out, nil))
}

// harness is a View with a fake OBS, a fake clock and a log the test reads.
type harness struct {
	view  *View
	obs   *fakeOBS
	clock *fakeClock
	log   *syncLog

	mu            sync.Mutex
	settings      obsws.Settings
	settingsErr   error
	settingsCalls int
}

// newHarness returns a View on a started fake OBS (when obs is not nil),
// showing source, with the fake clock.
func newHarness(t *testing.T, obs *fakeOBS, source string) *harness {
	t.Helper()
	test := &harness{obs: obs, clock: newFakeClock(), log: &syncLog{}}
	if obs != nil {
		test.settings = obsws.Settings{URL: obs.start(t), Password: obs.password, Enabled: true}
	}
	test.view = &View{
		Source:   source,
		Settings: test.readSettings,
		Log:      newLogger(test.log),
		now:      test.clock.Now,
	}
	return test
}

func (test *harness) readSettings() (obsws.Settings, error) {
	test.mu.Lock()
	defer test.mu.Unlock()
	test.settingsCalls++
	return test.settings, test.settingsErr
}

func (test *harness) setSettings(settings obsws.Settings, err error) {
	test.mu.Lock()
	defer test.mu.Unlock()
	test.settings, test.settingsErr = settings, err
}

func (test *harness) settingsCount() int {
	test.mu.Lock()
	defer test.mu.Unlock()
	return test.settingsCalls
}

// get serves one request; header holds name, value pairs.
func (test *harness) get(t *testing.T, target string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	return serve(t, test.view, http.MethodGet, target, header...)
}

// frame gets frame.jpg at the given width ("" for none).
func (test *harness) frame(t *testing.T, width string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	target := framePath
	if width != "" {
		target += "?" + url.Values{"width": {width}}.Encode()
	}
	return test.get(t, target, header...)
}

// serve serves one request from a phone at phoneAddr.
func serve(t *testing.T, view *View, method, target string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	return serveFrom(t, view, phoneAddr, method, target, header...)
}

// serveFrom serves one request from the client at remoteAddr (the request's
// RemoteAddr, as net/http sets it).
func serveFrom(t *testing.T, view *View, remoteAddr, method, target string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), waitTimeout)
	defer cancel()
	request := httptest.NewRequest(method, target, nil).WithContext(ctx)
	request.RemoteAddr = remoteAddr
	request.Host = phoneHost
	for index := 0; index+1 < len(header); index += 2 {
		request.Header.Set(header[index], header[index+1])
	}
	recorder := httptest.NewRecorder()
	view.ServeHTTP(recorder, request)
	return recorder
}

// closedURL returns a ws:// URL nothing listens on. Nothing can listen on
// TCP port 0 (a listen there picks another port), so a connect to it is
// always refused; a port taken free and closed again could be reused by
// another process before the test dials it.
func closedURL(t *testing.T) string {
	t.Helper()
	return "ws://127.0.0.1:0"
}

// expectFrame fails unless the response is 200 with body want.
func expectFrame(t *testing.T, recorder *httptest.ResponseRecorder, want string) {
	t.Helper()
	if recorder.Code != http.StatusOK || recorder.Body.String() != want {
		t.Fatalf("frame = %d %q, want 200 %q", recorder.Code, recorder.Body.String(), want)
	}
}

// expectUnavailable fails unless the response is 503 whose plain-text body
// contains every one of texts; it returns the body.
func expectUnavailable(t *testing.T, recorder *httptest.ResponseRecorder, texts ...string) string {
	t.Helper()
	body := recorder.Body.String()
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("frame = %d %q, want 503", recorder.Code, body)
	}
	if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/plain") {
		t.Errorf("Content-Type = %q, want text/plain", got)
	}
	for _, text := range texts {
		if !strings.Contains(body, text) {
			t.Errorf("body = %q, want it to contain %q", body, text)
		}
	}
	return body
}

// --- the page ---

func TestPageIsServedAtTheRootWithoutTouchingOBS(t *testing.T) {
	test := newHarness(t, &fakeOBS{}, "")
	recorder := test.get(t, pagePath)
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET %s = %d, want 200", pagePath, recorder.Code)
	}
	if got := recorder.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q, want text/html; charset=utf-8", got)
	}
	if body := recorder.Body.String(); !strings.Contains(body, "<html") || !strings.Contains(body, "frame.jpg") {
		t.Errorf("page = %q, want an HTML page loading frame.jpg", body[:min(len(body), 200)])
	}
	if got := test.obs.connectionCount(); got != 0 {
		t.Errorf("OBS connections after the page = %d, want 0 (OBS is connected lazily)", got)
	}
	if got := test.settingsCount(); got != 0 {
		t.Errorf("Settings calls after the page = %d, want 0", got)
	}
}

// The page's behaviour runs in the phone's browser; these are the marks of
// each task in its source. The Live check proves it works.
func TestPageRefreshesTheFrameKeepsTheScreenOnAndShowsErrorsAsText(t *testing.T) {
	test := newHarness(t, nil, "")
	page := test.get(t, pagePath).Body.String()
	required := []struct{ text, why string }{
		{"frame.jpg", "it loads the frame"},
		{"width=", "it asks for a frame as wide as the phone"},
		{"innerWidth", "it measures the phone's width"},
		{"devicePixelRatio", "it asks for the phone's physical pixels"},
		{"If-None-Match", "it sends the last ETag, so an unchanged frame is a 304"},
		{"setTimeout", "the next request is planned after the last one ends: one at a time"},
		{"1000", "it refreshes about once a second"},
		{"visibilitychange", "it pauses while hidden and resumes when shown"},
		{"<video", "a muted looping video keeps the screen on"},
		{"muted", "the video is muted"},
		{"loop", "the video loops"},
		{"playsinline", "the video plays inside the page on iOS"},
		{".play(", "the video is started"},
		{"textContent", "errors are shown as text"},
	}
	for _, want := range required {
		if !strings.Contains(page, want.text) {
			t.Errorf("page lacks %q: %s", want.text, want.why)
		}
	}
	forbidden := []struct{ text, why string }{
		{"wakeLock", "the Wake Lock API needs HTTPS; the page is plain HTTP"},
		{"setInterval", "an interval can stack requests; one request at a time"},
		{"innerHTML", "error text from OBS must not be parsed as HTML"},
	}
	for _, bad := range forbidden {
		if strings.Contains(page, bad.text) {
			t.Errorf("page contains %q: %s", bad.text, bad.why)
		}
	}
	if !regexp.MustCompile(`background(-color)?\s*:\s*(#000\b|#000000|black)`).MatchString(page) {
		t.Error("page background is not black")
	}
	// Only the page and frame.jpg are served, so everything else the page
	// needs (the video too) is inline.
	for _, match := range regexp.MustCompile(`\b(?:src|href)\s*=\s*["']([^"']*)["']`).FindAllStringSubmatch(page, -1) {
		if !strings.HasPrefix(match[1], "data:") {
			t.Errorf("page refers to %q, which is not served; inline it as a data: URL", match[1])
		}
	}
}

// --- paths ---

func TestUnknownPathsAndMethodsAre404WithoutTouchingOBS(t *testing.T) {
	test := newHarness(t, &fakeOBS{}, "")
	paths := []string{
		"//",
		"//frame.jpg",
		"/index.html",
		"/frame.png",
		"/frame.jpeg",
		"/FRAME.JPG",
		"/frame.jpg/",
		"/frame.jpg/x",
		"/x/",
		"/x/frame.jpg",
		// the old token paths are gone
		"/Tok3n_-abcdefghijklmnopqrstu/",
		"/Tok3n_-abcdefghijklmnopqrstu/frame.jpg",
		"/favicon.ico",
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			if got := test.get(t, path).Code; got != http.StatusNotFound {
				t.Errorf("GET %s = %d, want 404", path, got)
			}
		})
	}
	// The Phone View is read-only (E6): nothing but GET (and HEAD) answers.
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		for _, path := range []string{pagePath, framePath} {
			got := serve(t, test.view, method, path).Code
			if got != http.StatusNotFound && got != http.StatusMethodNotAllowed {
				t.Errorf("%s %s = %d, want 404 or 405", method, path, got)
			}
		}
	}
	if got := test.obs.connectionCount(); got != 0 {
		t.Errorf("OBS connections = %d, want 0", got)
	}
	if got := test.settingsCount(); got != 0 {
		t.Errorf("Settings calls = %d, want 0", got)
	}
}

// --- clients ---

func TestClientsOnTheLocalNetworkAreServed(t *testing.T) {
	clients := []string{
		"127.0.0.1:50000",
		"127.255.255.254:1",
		"[::1]:50000",
		"10.0.0.2:50000",
		"10.255.255.255:50000",
		"172.16.0.1:50000",
		"172.31.255.255:50000",
		"192.168.0.1:50000",
		"192.168.255.254:50000",
		"169.254.1.1:50000",
		"[fe80::1]:50000",
		"[fe80::1%wlan0]:50000",
		"[febf::1]:50000",
		"[fd00::5]:50000",
		"[fc00::1]:50000",
		"[::ffff:192.168.1.5]:50000",
		"[::ffff:127.0.0.1]:50000",
		"[::ffff:169.254.0.9]:50000",
	}
	for _, client := range clients {
		t.Run(client, func(t *testing.T) {
			test := newHarness(t, &fakeOBS{}, "")
			if got := serveFrom(t, test.view, client, http.MethodGet, pagePath).Code; got != http.StatusOK {
				t.Errorf("page for %s = %d, want 200", client, got)
			}
			expectFrame(t, serveFrom(t, test.view, client, http.MethodGet, framePath), "JPEG1")
		})
	}
}

// Anyone outside the home network gets 404 for everything, and OBS is never
// asked: the Phone View is only for the runner's own phone.
func TestClientsOutsideTheLocalNetworkAre404WithoutTouchingOBS(t *testing.T) {
	clients := []string{
		"8.8.8.8:50000",
		"192.0.2.1:1234", // httptest's default RemoteAddr
		"11.0.0.1:50000",
		"9.255.255.255:50000",
		"172.15.255.255:50000",
		"172.32.0.1:50000",
		"192.169.0.1:50000",
		"192.167.255.255:50000",
		"169.253.255.255:50000",
		"169.255.0.1:50000",
		"100.64.0.1:50000", // carrier-grade NAT, not a home network
		"128.0.0.1:50000",
		"0.0.0.0:50000",
		"255.255.255.255:50000",
		"224.0.0.251:5353",
		"[2001:db8::1]:50000",
		"[2a00:1450::1]:50000",
		"[fec0::1]:50000",
		"[fe00::1]:50000",
		"[::]:50000",
		"[ff02::1]:50000",
		"[::ffff:8.8.8.8]:50000",
		"[::ffff:100.64.0.1]:50000",
		// unparsable
		"",
		"nonsense",
		"192.168.1.5",
		"192.168.1.256:50000",
		"localhost:50000",
		"[::1:50000",
		"::1",
		"[192.168.1.5]x:50000",
	}
	test := newHarness(t, &fakeOBS{}, "")
	for _, client := range clients {
		t.Run(client, func(t *testing.T) {
			for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodDelete} {
				for _, path := range []string{pagePath, framePath, "/favicon.ico"} {
					recorder := serveFrom(t, test.view, client, method, path)
					if recorder.Code != http.StatusNotFound {
						t.Errorf("%s %s from %q = %d, want 404", method, path, client, recorder.Code)
					}
					if body := recorder.Body.String(); strings.Contains(body, "<html") || strings.Contains(body, "JPEG1") {
						t.Errorf("%s %s from %q shows the Phone View: %q", method, path, client, body)
					}
				}
			}
		})
	}
	if got := test.obs.connectionCount(); got != 0 {
		t.Errorf("OBS connections = %d, want 0", got)
	}
	if got := test.settingsCount(); got != 0 {
		t.Errorf("Settings calls = %d, want 0", got)
	}
}

// Only the connection's own address counts: a header names any address the
// client likes.
func TestForwardingHeadersAreNotTrusted(t *testing.T) {
	headers := []string{
		"X-Forwarded-For", "X-Real-Ip", "Forwarded", "X-Client-Ip", "True-Client-Ip", "Cf-Connecting-Ip",
	}
	localValue := map[string]string{"Forwarded": "for=192.168.1.20"}
	publicValue := map[string]string{"Forwarded": "for=8.8.8.8"}
	test := newHarness(t, &fakeOBS{}, "")
	for _, header := range headers {
		local, public := "192.168.1.20", "8.8.8.8"
		if value, ok := localValue[header]; ok {
			local, public = value, publicValue[header]
		}
		for _, path := range []string{pagePath, framePath} {
			if got := serveFrom(t, test.view, "8.8.8.8:50000", http.MethodGet, path, header, local).Code; got != http.StatusNotFound {
				t.Errorf("GET %s from 8.8.8.8 with %s: %s = %d, want 404", path, header, local, got)
			}
		}
		if got := test.obs.connectionCount(); got != 0 {
			t.Errorf("OBS connections after %s from outside = %d, want 0", header, got)
		}
		if got := serveFrom(t, test.view, phoneAddr, http.MethodGet, pagePath, header, public).Code; got != http.StatusOK {
			t.Errorf("GET / from %s with %s: %s = %d, want 200", phoneAddr, header, public, got)
		}
	}
	expectFrame(t, serveFrom(t, test.view, phoneAddr, http.MethodGet, framePath, "X-Forwarded-For", "8.8.8.8"), "JPEG1")
}

// --- the frame ---

func TestFrameIsAScreenshotOfTheFirstLiveSplitOneSource(t *testing.T) {
	test := newHarness(t, &fakeOBS{}, "")
	recorder := test.frame(t, "")
	expectFrame(t, recorder, "JPEG1")
	if got := recorder.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Errorf("Content-Type = %q, want image/jpeg", got)
	}
	if got := recorder.Header().Get("Cache-Control"); !strings.Contains(got, "no-cache") && !strings.Contains(got, "no-store") {
		t.Errorf("Cache-Control = %q, want no-cache (the page revalidates with the ETag)", got)
	}
	etag := recorder.Header().Get("ETag")
	if len(etag) < 3 || !strings.HasPrefix(etag, `"`) || !strings.HasSuffix(etag, `"`) {
		t.Errorf("ETag = %q, want a quoted, non-empty tag", etag)
	}
	if got := test.obs.last(t, "GetInputList")["inputKind"]; got != "livesplit-one" {
		t.Errorf("GetInputList inputKind = %v, want livesplit-one", got)
	}
	screenshot := test.obs.last(t, "GetSourceScreenshot")
	if screenshot["sourceName"] != "LiveSplit One" {
		t.Errorf("sourceName = %v, want the first livesplit-one source, LiveSplit One", screenshot["sourceName"])
	}
	if screenshot["imageFormat"] != "jpg" {
		t.Errorf("imageFormat = %v, want jpg", screenshot["imageFormat"])
	}
	if _, ok := screenshot["imageHeight"]; ok {
		t.Errorf("imageHeight = %v sent; only the width is set, so OBS keeps the aspect ratio", screenshot["imageHeight"])
	}
}

func TestFrameShowsTheObsSourceGivenWithoutLookingForOne(t *testing.T) {
	obs := &fakeOBS{}
	test := newHarness(t, obs, "My Timer")
	obs.set(func(obs *fakeOBS) { obs.image = []byte("MINE") })
	expectFrame(t, test.frame(t, ""), "MINE")
	if got := test.obs.last(t, "GetSourceScreenshot")["sourceName"]; got != "My Timer" {
		t.Errorf("sourceName = %v, want My Timer", got)
	}
	if got := obs.count("GetInputList"); got != 0 {
		t.Errorf("GetInputList requests = %d, want 0 when the source is given", got)
	}
}

func TestFrameIsScaledToThePhoneWidth(t *testing.T) {
	const none = -1
	tests := []struct {
		width string
		want  float64 // imageWidth asked of OBS; none when not sent
	}{
		{"", none},
		{"390", 390},
		{"1080", 1080},
		{"8", 8},
		{"7", 8},
		{"1", 8},
		{"4096", 4096},
		{"4097", 4096},
		{"100000", 4096},
		{"99999999999999999999999", none},
		{"0", none},
		{"-5", none},
		{"abc", none},
		{"390.5", none},
		{" 390", none},
	}
	for _, test := range tests {
		t.Run("width="+test.width, func(t *testing.T) {
			harness := newHarness(t, &fakeOBS{}, "")
			expectFrame(t, harness.frame(t, test.width), "JPEG1")
			got, sent := harness.obs.last(t, "GetSourceScreenshot")["imageWidth"]
			switch {
			case test.want == none && sent:
				t.Errorf("imageWidth = %v, want none for width %q", got, test.width)
			case test.want != none && got != test.want:
				t.Errorf("imageWidth = %v, want %v for width %q", got, test.want, test.width)
			}
		})
	}
}

func TestFrameIsReusedForOneSecond(t *testing.T) {
	test := newHarness(t, &fakeOBS{}, "")
	expectFrame(t, test.frame(t, "390"), "JPEG1")
	test.obs.set(func(obs *fakeOBS) { obs.image = []byte("JPEG2") })

	test.clock.advance(999 * time.Millisecond)
	expectFrame(t, test.frame(t, "390"), "JPEG1")
	if got := test.obs.count("GetSourceScreenshot"); got != 1 {
		t.Fatalf("screenshots within a second = %d, want 1", got)
	}

	test.clock.advance(time.Millisecond)
	expectFrame(t, test.frame(t, "390"), "JPEG2")
	if got := test.obs.count("GetSourceScreenshot"); got != 2 {
		t.Errorf("screenshots after a second = %d, want 2", got)
	}
}

func TestFrameOfAnotherWidthIsNotTheReusedOne(t *testing.T) {
	test := newHarness(t, &fakeOBS{}, "")
	expectFrame(t, test.frame(t, "390"), "JPEG1")
	test.clock.advance(500 * time.Millisecond)
	expectFrame(t, test.frame(t, "390"), "JPEG1")
	test.obs.set(func(obs *fakeOBS) { obs.image = []byte("WIDE") })
	test.clock.advance(100 * time.Millisecond)
	expectFrame(t, test.frame(t, "800"), "WIDE")
	if got := test.obs.count("GetSourceScreenshot"); got != 2 {
		t.Errorf("screenshots = %d, want 2 (one per width)", got)
	}
	if got := test.obs.last(t, "GetSourceScreenshot")["imageWidth"]; got != float64(800) {
		t.Errorf("imageWidth = %v, want 800", got)
	}
}

func TestUnchangedFrameIs304(t *testing.T) {
	test := newHarness(t, &fakeOBS{}, "")
	first := test.frame(t, "")
	expectFrame(t, first, "JPEG1")
	etag := first.Header().Get("ETag")

	// The reused frame.
	test.clock.advance(500 * time.Millisecond)
	cached := test.frame(t, "", "If-None-Match", etag)
	if cached.Code != http.StatusNotModified || cached.Body.Len() != 0 {
		t.Fatalf("reused frame with its ETag = %d %q, want 304 and no body", cached.Code, cached.Body.String())
	}
	if got := cached.Header().Get("ETag"); got != etag {
		t.Errorf("304 ETag = %q, want %q", got, etag)
	}

	// A new screenshot of the same picture.
	test.clock.advance(time.Second)
	same := test.frame(t, "", "If-None-Match", etag)
	if same.Code != http.StatusNotModified || same.Body.Len() != 0 {
		t.Fatalf("new screenshot of an unchanged picture = %d %q, want 304 and no body", same.Code, same.Body.String())
	}
	if got := test.obs.count("GetSourceScreenshot"); got != 2 {
		t.Errorf("screenshots = %d, want 2", got)
	}

	// Another tag gets the whole picture.
	test.clock.advance(time.Second)
	expectFrame(t, test.frame(t, "", "If-None-Match", `"something-else"`), "JPEG1")
	if got := test.frame(t, "", "If-None-Match", `"something-else"`).Header().Get("ETag"); got != etag {
		t.Errorf("ETag of the same picture = %q, want %q", got, etag)
	}

	// A changed picture is sent whole, with a new tag.
	test.obs.set(func(obs *fakeOBS) { obs.image = []byte("JPEG2") })
	test.clock.advance(time.Second)
	changed := test.frame(t, "", "If-None-Match", etag)
	expectFrame(t, changed, "JPEG2")
	if got := changed.Header().Get("ETag"); got == etag || got == "" {
		t.Errorf("ETag of a changed picture = %q, want a new one (old %q)", got, etag)
	}
}

func TestPhonesAtTheSameTimeShareOneScreenshot(t *testing.T) {
	test := newHarness(t, &fakeOBS{}, "")
	const phones = 8
	codes := make(chan *httptest.ResponseRecorder, phones)
	var group sync.WaitGroup
	for range phones {
		group.Add(1)
		go func() {
			defer group.Done()
			codes <- test.frame(t, "390")
		}()
	}
	group.Wait()
	close(codes)
	for recorder := range codes {
		if recorder.Code != http.StatusOK || recorder.Body.String() != "JPEG1" {
			t.Errorf("frame = %d %q, want 200 JPEG1", recorder.Code, recorder.Body.String())
		}
	}
	if got := test.obs.count("GetSourceScreenshot"); got != 1 {
		t.Errorf("screenshots for %d phones at once = %d, want 1", phones, got)
	}
	if got := test.obs.connectionCount(); got != 1 {
		t.Errorf("OBS connections = %d, want 1", got)
	}
}

func TestOBSIsConnectedOnceAndTheConnectionKept(t *testing.T) {
	test := newHarness(t, &fakeOBS{}, "")
	for range 3 {
		expectFrame(t, test.frame(t, ""), "JPEG1")
		test.clock.advance(time.Second)
	}
	if got := test.obs.count("GetSourceScreenshot"); got != 3 {
		t.Errorf("screenshots = %d, want 3", got)
	}
	if got := test.obs.connectionCount(); got != 1 {
		t.Errorf("OBS connections = %d, want 1", got)
	}
	if got := test.settingsCount(); got != 1 {
		t.Errorf("Settings calls = %d, want 1 (read per connect)", got)
	}
	if got := test.obs.count("GetInputList"); got != 1 {
		t.Errorf("GetInputList requests = %d, want 1 (the source is found once per connection)", got)
	}
}

// --- errors ---

func TestFrameWhenOBSWebSocketServerIsOff(t *testing.T) {
	// The real clock: a View's zero clock is time.Now.
	view := &View{
		Settings: func() (obsws.Settings, error) {
			return obsws.Settings{URL: closedURL(t), Enabled: false}, nil
		},
		Log: newLogger(&syncLog{}),
	}
	recorder := serve(t, view, http.MethodGet, framePath)
	expectUnavailable(t, recorder, "WebSocket server is off", "WebSocket Server Settings")
}

func TestFrameWhenOBSIsNotReachable(t *testing.T) {
	test := newHarness(t, nil, "")
	test.setSettings(obsws.Settings{URL: closedURL(t), Enabled: true}, nil)
	body := expectUnavailable(t, test.frame(t, ""), "cannot connect to OBS")
	if strings.Contains(body, "is off") {
		t.Errorf("body = %q: OBS's settings say the server is on", body)
	}
}

func TestFrameWhenOBSSettingsCannotBeRead(t *testing.T) {
	test := newHarness(t, nil, "")
	test.setSettings(obsws.Settings{}, errors.New("no config"))
	expectUnavailable(t, test.frame(t, ""), "OBS WebSocket settings", "no config")
}

// OBS's config file can be older than OBS's running state: a server that
// answers is used even when the settings say it is off.
func TestFrameWhenSettingsSayOffButOBSAnswers(t *testing.T) {
	test := newHarness(t, &fakeOBS{}, "")
	settings, _ := test.readSettings()
	settings.Enabled = false
	test.setSettings(settings, nil)
	expectFrame(t, test.frame(t, ""), "JPEG1")
}

func TestFrameWithAWrongOBSPassword(t *testing.T) {
	test := newHarness(t, &fakeOBS{password: "secret"}, "")
	settings, _ := test.readSettings()
	settings.Password = "wrong"
	test.setSettings(settings, nil)
	expectUnavailable(t, test.frame(t, ""), "password")
}

func TestFrameWithThePasswordFromTheSettings(t *testing.T) {
	test := newHarness(t, &fakeOBS{password: "secret"}, "")
	expectFrame(t, test.frame(t, ""), "JPEG1")
}

func TestFrameWithoutALiveSplitOneSource(t *testing.T) {
	test := newHarness(t, &fakeOBS{inputs: []string{}}, "")
	expectUnavailable(t, test.frame(t, ""), "livesplit-one")
	if got := test.obs.count("GetSourceScreenshot"); got != 0 {
		t.Errorf("screenshots = %d, want 0 without a source", got)
	}
}

func TestFrameOfAMissingSourceSaysWhatOBSSaid(t *testing.T) {
	obs := &fakeOBS{screenshotFail: "No source was found by the name of `Nope`."}
	test := newHarness(t, obs, "Nope")
	expectUnavailable(t, test.frame(t, ""), "No source was found by the name of `Nope`.")
}

func TestFrameBacksOffForTwoSecondsAfterAnError(t *testing.T) {
	t.Run("OBS answers with an error", func(t *testing.T) {
		obs := &fakeOBS{screenshotFail: "busy"}
		test := newHarness(t, obs, "")
		first := expectUnavailable(t, test.frame(t, ""), "busy")
		for _, step := range []time.Duration{500 * time.Millisecond, 500 * time.Millisecond, 999 * time.Millisecond} {
			test.clock.advance(step)
			if got := expectUnavailable(t, test.frame(t, "")); got != first {
				t.Errorf("error within the back-off = %q, want the first one %q", got, first)
			}
		}
		if got := obs.count("GetSourceScreenshot"); got != 1 {
			t.Fatalf("screenshots asked within 2 s of an error = %d, want 1", got)
		}
		obs.set(func(obs *fakeOBS) { obs.screenshotFail = "" })
		test.clock.advance(time.Millisecond) // 2 s after the error
		expectFrame(t, test.frame(t, ""), "JPEG1")
	})
	t.Run("settings cannot be read", func(t *testing.T) {
		test := newHarness(t, &fakeOBS{}, "")
		good, _ := test.readSettings()
		test.setSettings(obsws.Settings{}, errors.New("no config"))
		calls := test.settingsCount()
		expectUnavailable(t, test.frame(t, ""), "no config")
		test.clock.advance(1999 * time.Millisecond)
		expectUnavailable(t, test.frame(t, ""), "no config")
		if got := test.settingsCount() - calls; got != 1 {
			t.Fatalf("Settings calls within 2 s of an error = %d, want 1", got)
		}
		test.setSettings(good, nil)
		test.clock.advance(time.Millisecond)
		expectFrame(t, test.frame(t, ""), "JPEG1")
	})
	t.Run("an error after working frames", func(t *testing.T) {
		obs := &fakeOBS{}
		test := newHarness(t, obs, "")
		expectFrame(t, test.frame(t, ""), "JPEG1")
		test.clock.advance(time.Second)
		obs.set(func(obs *fakeOBS) { obs.screenshotFail = "busy" })
		expectUnavailable(t, test.frame(t, ""), "busy")
		obs.set(func(obs *fakeOBS) { obs.screenshotFail = "" })
		test.clock.advance(1999 * time.Millisecond)
		expectUnavailable(t, test.frame(t, ""), "busy")
		if got := obs.count("GetSourceScreenshot"); got != 2 {
			t.Fatalf("screenshots = %d, want 2 (none within the back-off)", got)
		}
		test.clock.advance(time.Millisecond)
		expectFrame(t, test.frame(t, ""), "JPEG1")
	})
}

func TestFrameReconnectsAfterOBSDropsTheConnection(t *testing.T) {
	obs := &fakeOBS{}
	test := newHarness(t, obs, "")
	expectFrame(t, test.frame(t, ""), "JPEG1")
	obs.set(func(obs *fakeOBS) {
		obs.drop = true
		obs.image = []byte("AGAIN")
	})
	test.clock.advance(time.Second)
	recorder := test.frame(t, "")
	if recorder.Code != http.StatusOK {
		expectUnavailable(t, recorder)
		test.clock.advance(2 * time.Second)
		recorder = test.frame(t, "")
	}
	expectFrame(t, recorder, "AGAIN")
	if got := obs.connectionCount(); got != 2 {
		t.Errorf("OBS connections = %d, want 2", got)
	}
}

// A phone that gives up (its request's context ends) never leaves the View
// waiting for OBS, and the next frame after the back-off works again.
func TestFrameStopsWaitingForOBSWhenThePhoneGivesUp(t *testing.T) {
	obs := &fakeOBS{hang: true}
	test := newHarness(t, obs, "")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	request := httptest.NewRequest(http.MethodGet, framePath, nil).WithContext(ctx)
	request.RemoteAddr = phoneAddr
	request.Host = phoneHost
	recorder := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		test.view.ServeHTTP(recorder, request)
	}()
	select {
	case <-done:
	case <-time.After(waitTimeout):
		t.Fatal("the View kept waiting for OBS after the phone gave up")
	}
	if recorder.Code != http.StatusServiceUnavailable {
		t.Errorf("frame = %d, want 503", recorder.Code)
	}
	obs.set(func(obs *fakeOBS) { obs.hang = false })
	test.clock.advance(2 * time.Second)
	expectFrame(t, test.frame(t, ""), "JPEG1")
}

func TestFrameErrorsAreLoggedOnceAndTheRecoveryToo(t *testing.T) {
	obs := &fakeOBS{screenshotFail: "busy"}
	test := newHarness(t, obs, "")
	for range 3 {
		expectUnavailable(t, test.frame(t, ""), "busy")
		test.clock.advance(2 * time.Second)
	}
	if got := obs.count("GetSourceScreenshot"); got != 3 {
		t.Fatalf("screenshots = %d, want 3 (one per back-off)", got)
	}
	if got := test.log.lines("level=WARN"); len(got) != 1 || !strings.Contains(got[0], "busy") {
		t.Fatalf("warnings = %q, want one naming the error", got)
	}
	if got := test.log.lines("level=INFO"); len(got) != 0 {
		t.Fatalf("info lines before the recovery = %q, want none", got)
	}

	obs.set(func(obs *fakeOBS) { obs.screenshotFail = "" })
	expectFrame(t, test.frame(t, ""), "JPEG1")
	if got := test.log.lines("level=INFO"); len(got) != 1 {
		t.Fatalf("info lines after the recovery = %q, want one", got)
	}

	// A new failure after the recovery is news again.
	obs.set(func(obs *fakeOBS) { obs.screenshotFail = "busy" })
	test.clock.advance(time.Second)
	expectUnavailable(t, test.frame(t, ""), "busy")
	if got := test.log.lines("level=WARN"); len(got) != 2 {
		t.Errorf("warnings = %q, want two", got)
	}
	// Frames that work log nothing.
	obs.set(func(obs *fakeOBS) { obs.screenshotFail = "" })
	test.clock.advance(2 * time.Second)
	expectFrame(t, test.frame(t, ""), "JPEG1")
	infos := len(test.log.lines("level=INFO"))
	test.clock.advance(time.Second)
	expectFrame(t, test.frame(t, ""), "JPEG1")
	if got := len(test.log.lines("level=INFO")); got != infos {
		t.Errorf("info lines grew from %d to %d on a frame that just worked", infos, got)
	}
}

func TestFrameErrorsOfAnotherKindAreLoggedAgain(t *testing.T) {
	obs := &fakeOBS{screenshotFail: "busy"}
	test := newHarness(t, obs, "")
	expectUnavailable(t, test.frame(t, ""), "busy")
	obs.set(func(obs *fakeOBS) { obs.screenshotFail = "gone" })
	test.clock.advance(2 * time.Second)
	expectUnavailable(t, test.frame(t, ""), "gone")
	if got := test.log.lines("level=WARN"); len(got) != 2 {
		t.Errorf("warnings = %q, want one per distinct error", got)
	}
}
