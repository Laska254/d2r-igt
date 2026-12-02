package obsws

// Tests added after the staged ones (which stay frozen): the wire details the
// fake in fake_test.go does not check, and encoding errors.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

func TestRequestRejectsUnencodableData(t *testing.T) {
	f := &fakeOBS{noAuth: true}
	c := dial(t, f, "")
	if err := c.Request(testCtx(t), "GetVersion", make(chan int), nil); err == nil {
		t.Error("Request with data that cannot be encoded returned no error")
	}
}

// TestDialOffersSubprotocolAndReadsLargeScreenshot serves a screenshot above
// the library's default 32 KiB read limit and records the subprotocol.
func TestDialOffersSubprotocolAndReadsLargeScreenshot(t *testing.T) {
	payload := bytes.Repeat([]byte("x"), 200<<10)
	protocol := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"obswebsocket.json"}})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		protocol <- conn.Subprotocol()
		ctx := r.Context()
		send := func(op int, d any) {
			data, _ := json.Marshal(map[string]any{"op": op, "d": d})
			conn.Write(ctx, websocket.MessageText, data)
		}
		send(0, map[string]any{"rpcVersion": 1})
		conn.Read(ctx) // Identify
		send(2, map[string]any{"negotiatedRpcVersion": 1})
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var m struct {
			D map[string]any `json:"d"`
		}
		json.Unmarshal(data, &m)
		send(7, map[string]any{
			"requestId":     m.D["requestId"],
			"requestStatus": okStatus(),
			"responseData":  map[string]string{"imageData": "data:image/jpg;base64," + base64.StdEncoding.EncodeToString(payload)},
		})
	}))
	t.Cleanup(srv.Close)

	c, err := Dial(testCtx(t), Settings{URL: "ws" + strings.TrimPrefix(srv.URL, "http")})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	if got := <-protocol; got != "obswebsocket.json" {
		t.Errorf("negotiated subprotocol = %q, want obswebsocket.json", got)
	}
	img, err := c.Screenshot(testCtx(t), "LiveSplit One")
	if err != nil {
		t.Fatalf("Screenshot: %v", err)
	}
	if !bytes.Equal(img, payload) {
		t.Errorf("Screenshot returned %d bytes, want %d", len(img), len(payload))
	}
}
