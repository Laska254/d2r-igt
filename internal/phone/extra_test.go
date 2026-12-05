package phone

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFrameGivesUpOnAHungOBS(t *testing.T) {
	obs := &fakeOBS{hang: true}
	test := newHarness(t, obs, "")
	test.view.timeout = 100 * time.Millisecond
	expectUnavailable(t, test.frame(t, ""), "screenshot of OBS source")
	if got := test.log.lines("level=WARN"); len(got) != 1 {
		t.Errorf("warnings = %q, want one", got)
	}
}

func TestAPhoneThatGivesUpIsNotAnError(t *testing.T) {
	obs := &fakeOBS{hang: true}
	test := newHarness(t, obs, "")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	request := httptest.NewRequest(http.MethodGet, framePath, nil).WithContext(ctx)
	request.RemoteAddr = phoneAddr
	request.Host = phoneHost
	test.view.ServeHTTP(httptest.NewRecorder(), request)
	if got := test.log.lines("level=WARN"); len(got) != 0 {
		t.Errorf("warnings = %q, want none", got)
	}
	// No back-off: the next phone asks OBS at once.
	obs.set(func(obs *fakeOBS) { obs.hang = false })
	expectFrame(t, test.frame(t, ""), "JPEG1")
}

func TestAPhoneThatGaveUpWhileWaitingLeavesOBSAlone(t *testing.T) {
	test := newHarness(t, &fakeOBS{}, "")
	expectFrame(t, test.frame(t, ""), "JPEG1")
	test.clock.advance(time.Second)

	// Another phone has the View while this one gives up.
	test.view.mu.Lock()
	ctx, cancel := context.WithCancel(context.Background())
	request := httptest.NewRequest(http.MethodGet, framePath, nil).WithContext(ctx)
	request.RemoteAddr = phoneAddr
	request.Host = phoneHost
	recorder := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		test.view.ServeHTTP(recorder, request)
	}()
	cancel()
	test.view.mu.Unlock()
	select {
	case <-done:
	case <-time.After(waitTimeout):
		t.Fatal("the request of the phone that gave up did not end")
	}

	expectUnavailable(t, recorder, "context canceled")
	if got := test.obs.count("GetSourceScreenshot"); got != 1 {
		t.Errorf("screenshots = %d, want 1: none for a phone that gave up", got)
	}
	// No back-off, and the connection is the one from before.
	expectFrame(t, test.frame(t, ""), "JPEG1")
	if got := test.obs.connectionCount(); got != 1 {
		t.Errorf("OBS connections = %d, want 1", got)
	}
	if got := test.log.lines("level=WARN"); len(got) != 0 {
		t.Errorf("warnings = %q, want none", got)
	}
}

func TestHeadIsAnsweredLikeGetWithoutABody(t *testing.T) {
	test := newHarness(t, nil, "")
	server := httptest.NewServer(test.view)
	defer server.Close()
	client := server.Client()
	client.Timeout = waitTimeout
	response, err := client.Head(server.URL + pagePath)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || len(body) != 0 {
		t.Errorf("HEAD page = %d with %d bytes, want 200 without a body", response.StatusCode, len(body))
	}
	if got := response.Header.Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q, want text/html; charset=utf-8", got)
	}
}

func TestOtherMethodsAreToldWhichAreAllowed(t *testing.T) {
	test := newHarness(t, nil, "")
	for _, path := range []string{pagePath, framePath} {
		recorder := serve(t, test.view, http.MethodPost, path)
		if recorder.Code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s = %d, want 405", path, recorder.Code)
		}
		if got := recorder.Header().Get("Allow"); got != "GET, HEAD" {
			t.Errorf("POST %s: Allow = %q, want GET, HEAD", path, got)
		}
	}
}

func TestCloseDropsTheConnectionToOBS(t *testing.T) {
	test := newHarness(t, &fakeOBS{}, "")
	expectFrame(t, test.frame(t, ""), "JPEG1")
	test.view.Close()
	if test.view.client != nil {
		t.Error("the connection to OBS is still kept after Close")
	}
	test.view.Close() // without a connection it does nothing
}

func TestScreenshotsTooOldToServeAreDropped(t *testing.T) {
	test := newHarness(t, &fakeOBS{}, "")
	expectFrame(t, test.frame(t, "100"), "JPEG1")
	test.clock.advance(time.Second)
	expectFrame(t, test.frame(t, "200"), "JPEG1")
	if _, kept := test.view.frames[200]; !kept || len(test.view.frames) != 1 {
		t.Errorf("kept screenshots = %d, want only the width just taken", len(test.view.frames))
	}
}

func TestURLsOfAListenerThatIsNotTCP(t *testing.T) {
	if got := URLs(&net.UnixAddr{Name: "socket"}, nil); got != nil {
		t.Errorf("URLs = %q, want none", got)
	}
}
