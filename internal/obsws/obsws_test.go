package obsws

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func testCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func dial(t *testing.T, f *fakeOBS, password string) *Client {
	t.Helper()
	c, err := Dial(testCtx(t), Settings{URL: f.start(t), Password: password})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestAuthStringMatchesProtocolExample(t *testing.T) {
	// Example from the obs-websocket protocol documentation.
	got := authString("supersecretpassword", "lM1GncleQOaCu9lT1yeUZhFYnqhsLLP1G5lAGo3ixaI=", "+IxH4CnCiqpX1rM9scsNynZzbOe4KhDeYcTNS3PDaeY=")
	if want := "1Ct943GAT+6YQUUX47Ia/ncufilbe6+oD6lY+5kaCu4="; got != want {
		t.Errorf("authString = %q, want %q", got, want)
	}
}

func TestScreenshotFlow(t *testing.T) {
	c := dial(t, &fakeOBS{password: "secret"}, "secret")
	ctx := testCtx(t)

	name, err := c.FindInput(ctx, "livesplit-one")
	if err != nil || name != "LiveSplit One" {
		t.Fatalf("FindInput = %q, %v", name, err)
	}
	img, err := c.Screenshot(ctx, name)
	if err != nil || string(img) != "JPEGDATA" {
		t.Fatalf("Screenshot = %q, %v", img, err)
	}
}

func TestDialIdentifiesWithoutEventsAndWithAuthentication(t *testing.T) {
	f := &fakeOBS{password: "secret"}
	dial(t, f, "secret")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.identify["rpcVersion"] != float64(1) {
		t.Errorf("rpcVersion = %v, want 1", f.identify["rpcVersion"])
	}
	if v, ok := f.identify["eventSubscriptions"]; !ok || v != float64(0) {
		t.Errorf("eventSubscriptions = %v (present %v), want 0", v, ok)
	}
	if f.identify["authentication"] != authString("secret", fakeSalt, fakeChallenge) {
		t.Errorf("authentication = %v", f.identify["authentication"])
	}
}

func TestDialWithoutAuthenticationSendsNoAuthString(t *testing.T) {
	f := &fakeOBS{noAuth: true}
	dial(t, f, "")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.identify == nil {
		t.Fatal("OBS received no Identify message")
	}
	if _, ok := f.identify["authentication"]; ok {
		t.Errorf("Identify carries authentication %v although OBS asked for none", f.identify["authentication"])
	}
}

func TestDialWrongPasswordIsErrWrongPassword(t *testing.T) {
	f := &fakeOBS{password: "secret"}
	c, err := Dial(testCtx(t), Settings{URL: f.start(t), Password: "wrong"})
	if c != nil {
		c.Close()
		t.Error("Dial returned a client for a wrong password")
	}
	if !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("err = %v, want ErrWrongPassword", err)
	}
	if !strings.Contains(ErrWrongPassword.Error(), "password") {
		t.Errorf("ErrWrongPassword = %q, want it to mention the password", ErrWrongPassword)
	}
}

func TestDialFailures(t *testing.T) {
	tests := []struct {
		name string
		fake *fakeOBS
	}{
		{"closed before Hello", &fakeOBS{dropAfterAccept: true}},
		{"Hello is not JSON", &fakeOBS{helloRaw: "not json"}},
		{"Hello d is malformed", &fakeOBS{helloRaw: `{"op":0,"d":"text"}`}},
		{"closed instead of Identified", &fakeOBS{noAuth: true, identifiedCode: 4000}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Dial(testCtx(t), Settings{URL: tt.fake.start(t)})
			if err == nil {
				c.Close()
				t.Fatal("Dial succeeded, want an error")
			}
			if errors.Is(err, ErrWrongPassword) {
				t.Errorf("err = %v, must not be ErrWrongPassword", err)
			}
		})
	}
}

func TestDialUnreachableServer(t *testing.T) {
	f := &fakeOBS{}
	url := f.start(t)
	// A closed server: start a second one and stop it by using a bad port.
	_, err := Dial(testCtx(t), Settings{URL: strings.Replace(url, "127.0.0.1:", "127.0.0.1:1", 1)})
	if err == nil {
		t.Fatal("Dial succeeded against nothing")
	}
}

func TestDialHonoursContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &fakeOBS{}
	if _, err := Dial(ctx, Settings{URL: f.start(t)}); err == nil {
		t.Fatal("Dial with a cancelled context succeeded")
	}
}

func TestScreenshotRequestsJPEGQuality85(t *testing.T) {
	f := &fakeOBS{password: "p"}
	c := dial(t, f, "p")
	if _, err := c.Screenshot(testCtx(t), "LiveSplit One"); err != nil {
		t.Fatal(err)
	}
	req := f.lastRequest(t)
	if req["requestType"] != "GetSourceScreenshot" {
		t.Errorf("requestType = %v", req["requestType"])
	}
	if id, ok := req["requestId"].(string); !ok || id == "" {
		t.Errorf("requestId = %v, want a non-empty string", req["requestId"])
	}
	data, _ := req["requestData"].(map[string]any)
	if data["sourceName"] != "LiveSplit One" || data["imageFormat"] != "jpg" || data["imageCompressionQuality"] != float64(85) {
		t.Errorf("requestData = %v", data)
	}
}

func TestScreenshotOfMissingSourceIsRequestError(t *testing.T) {
	c := dial(t, &fakeOBS{password: "p"}, "p")
	img, err := c.Screenshot(testCtx(t), "Missing")
	if img != nil {
		t.Errorf("image = %q, want nil", img)
	}
	var re *RequestError
	if !errors.As(err, &re) {
		t.Fatalf("err = %v, want a *RequestError", err)
	}
	if re.Type != "GetSourceScreenshot" || re.Code != 600 || !strings.Contains(re.Comment, "No source") {
		t.Errorf("RequestError = %+v", re)
	}
	if !strings.Contains(err.Error(), "No source") {
		t.Errorf("message %q does not carry OBS's comment", err)
	}
}

func TestRequestErrorMessage(t *testing.T) {
	e := &RequestError{Type: "GetInputList", Code: 600, Comment: "No source"}
	if got, want := e.Error(), "GetInputList failed (code 600): No source"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

func TestScreenshotRejectsBadImageData(t *testing.T) {
	tests := []struct {
		name      string
		imageData string
	}{
		{"no data URL prefix", "JPEGDATA"},
		{"invalid base64", "data:image/jpg;base64,***"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeOBS{password: "p", handle: func(id any, _ string, _ map[string]any, send sendFunc) {
				respond(send, id, map[string]string{"imageData": tt.imageData})
			}}
			c := dial(t, f, "p")
			if img, err := c.Screenshot(testCtx(t), "x"); err == nil {
				t.Errorf("Screenshot = %q, nil; want an error", img)
			}
		})
	}
}

func TestFindInputAsksForTheKindAndReturnsTheFirst(t *testing.T) {
	f := &fakeOBS{password: "p", handle: func(id any, _ string, _ map[string]any, send sendFunc) {
		respond(send, id, map[string]any{"inputs": []map[string]string{{"inputName": "First"}, {"inputName": "Second"}}})
	}}
	c := dial(t, f, "p")
	name, err := c.FindInput(testCtx(t), "livesplit-one")
	if err != nil || name != "First" {
		t.Fatalf("FindInput = %q, %v", name, err)
	}
	req := f.lastRequest(t)
	data, _ := req["requestData"].(map[string]any)
	if req["requestType"] != "GetInputList" || data["inputKind"] != "livesplit-one" {
		t.Errorf("request = %v", req)
	}
}

func TestFindInputWithoutInputsIsErrNoInput(t *testing.T) {
	f := &fakeOBS{password: "p", handle: func(id any, _ string, _ map[string]any, send sendFunc) {
		respond(send, id, map[string]any{"inputs": []map[string]string{}})
	}}
	c := dial(t, f, "p")
	name, err := c.FindInput(testCtx(t), "browser_source")
	if name != "" || !errors.Is(err, ErrNoInput) {
		t.Fatalf("FindInput = %q, %v; want ErrNoInput", name, err)
	}
	if !strings.Contains(err.Error(), "browser_source") {
		t.Errorf("err = %q, want it to name the kind", err)
	}
}

func TestFindInputPassesOnRequestError(t *testing.T) {
	f := &fakeOBS{password: "p", handle: func(id any, _ string, _ map[string]any, send sendFunc) {
		fail(send, id, 500, "busy")
	}}
	c := dial(t, f, "p")
	var re *RequestError
	if _, err := c.FindInput(testCtx(t), "x"); !errors.As(err, &re) {
		t.Fatalf("err = %v, want a *RequestError", err)
	}
}

func TestRequestMatchesResponseByIDSkippingOthers(t *testing.T) {
	f := &fakeOBS{password: "p", handle: func(id any, _ string, _ map[string]any, send sendFunc) {
		respond(send, "stale-id", map[string]string{"v": "wrong"})
		respond(send, id, map[string]string{"v": "right"})
	}}
	c := dial(t, f, "p")
	var got struct{ V string }
	if err := c.Request(testCtx(t), "Anything", nil, &got); err != nil || got.V != "right" {
		t.Fatalf("Request = %+v, %v", got, err)
	}
}

func TestRequestIDsAreUniquePerRequest(t *testing.T) {
	f := &fakeOBS{password: "p"}
	c := dial(t, f, "p")
	for range 2 {
		if _, err := c.FindInput(testCtx(t), "k"); err != nil {
			t.Fatal(err)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) != 2 || f.requests[0]["requestId"] == f.requests[1]["requestId"] {
		t.Errorf("requests = %v, want two different ids", f.requests)
	}
}

func TestRequestWithoutDataOrResponseData(t *testing.T) {
	f := &fakeOBS{password: "p", handle: func(id any, _ string, _ map[string]any, send sendFunc) {
		respond(send, id, nil)
	}}
	c := dial(t, f, "p")
	ctx := testCtx(t)
	var into struct{ V string }
	if err := c.Request(ctx, "NoData", nil, &into); err != nil {
		t.Errorf("empty responseData: %v", err)
	}
	if _, ok := f.lastRequest(t)["requestData"]; ok {
		t.Error("requestData sent although data was nil")
	}
	if err := c.Request(ctx, "NoInto", map[string]any{"a": 1}, nil); err != nil {
		t.Errorf("nil into: %v", err)
	}
}

func TestRequestIntoNilIgnoresResponseData(t *testing.T) {
	f := &fakeOBS{password: "p"}
	c := dial(t, f, "p")
	if err := c.Request(testCtx(t), "GetInputList", map[string]any{"inputKind": "k"}, nil); err != nil {
		t.Fatal(err)
	}
	if f.lastRequest(t)["requestType"] != "GetInputList" {
		t.Error("OBS did not receive the request")
	}
}

func TestRequestRejectsUndecodableResponseData(t *testing.T) {
	f := &fakeOBS{password: "p", handle: func(id any, _ string, _ map[string]any, send sendFunc) {
		respond(send, id, "a string")
	}}
	c := dial(t, f, "p")
	var into struct{ V string }
	if err := c.Request(testCtx(t), "Bad", nil, &into); err == nil {
		t.Fatal("Request decoded a string into a struct without error")
	}
}

func TestRequestFailsWhenConnectionIsGone(t *testing.T) {
	f := &fakeOBS{password: "p", dropAfterIdentified: true}
	c := dial(t, f, "p")
	ctx := testCtx(t)
	// The first request may or may not fail at write; one of them must fail
	// at read, and none may hang.
	var err error
	for range 3 {
		if err = c.Request(ctx, "X", nil, nil); err != nil {
			break
		}
	}
	if err == nil {
		t.Fatal("Request on a closed connection succeeded")
	}
}

func TestRequestHonoursContext(t *testing.T) {
	f := &fakeOBS{password: "p", handle: func(any, string, map[string]any, sendFunc) {}} // never answers
	c := dial(t, f, "p")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := c.Request(ctx, "Slow", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
}

func TestRequestsFromSeveralGoroutinesAreSerialised(t *testing.T) {
	c := dial(t, &fakeOBS{password: "p"}, "p")
	ctx := testCtx(t)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			img, err := c.Screenshot(ctx, "LiveSplit One")
			if err == nil && string(img) != "JPEGDATA" {
				err = errors.New("wrong image " + string(img))
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
}

func TestCloseClosesTheConnection(t *testing.T) {
	c := dial(t, &fakeOBS{password: "p"}, "p")
	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := c.Request(testCtx(t), "X", nil, nil); err == nil {
		t.Error("Request after Close succeeded")
	}
}

func writeConfig(t *testing.T, dir, content string) {
	t.Helper()
	p := filepath.Join(dir, "plugin_config", "obs-websocket", "config.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadSettings(t *testing.T) {
	tests := []struct {
		name   string
		config string
		want   Settings
	}{
		{"port, password and enabled",
			`{"server_enabled":true,"server_port":4456,"auth_required":true,"server_password":"pw"}`,
			Settings{URL: "ws://127.0.0.1:4456", Password: "pw", Enabled: true}},
		{"password ignored when auth is off",
			`{"server_enabled":true,"server_port":4455,"auth_required":false,"server_password":"leftover"}`,
			Settings{URL: "ws://127.0.0.1:4455", Enabled: true}},
		{"port defaults to 4455",
			`{"server_enabled":false}`,
			Settings{URL: "ws://127.0.0.1:4455"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, tt.config)
			got, err := ReadSettings(dir)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("settings = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestReadSettingsErrors(t *testing.T) {
	t.Run("missing file", func(t *testing.T) {
		_, err := ReadSettings(t.TempDir())
		if !errors.Is(err, os.ErrNotExist) {
			t.Errorf("err = %v, want os.ErrNotExist", err)
		}
	})
	t.Run("invalid JSON", func(t *testing.T) {
		dir := t.TempDir()
		writeConfig(t, dir, "{not json")
		s, err := ReadSettings(dir)
		if err == nil {
			t.Fatal("no error for invalid JSON")
		}
		if s != (Settings{}) {
			t.Errorf("settings = %+v, want zero", s)
		}
	})
}
