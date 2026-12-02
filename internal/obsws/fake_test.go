package obsws

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
)

const (
	fakeSalt      = "salt123"
	fakeChallenge = "challenge456"
)

// sendFunc writes one obs-websocket message (op and d) to the client.
type sendFunc func(op int, d any)

// fakeOBS imitates obs-websocket 5. Zero fields give the normal behaviour:
// authentication with password, a "LiveSplit One" input, screenshots.
type fakeOBS struct {
	password string
	noAuth   bool // Hello without an authentication challenge

	// helloRaw, when set, is sent instead of the Hello message.
	helloRaw string
	// dropAfterAccept closes the socket before sending Hello.
	dropAfterAccept bool
	// identifiedCode, when non-zero, closes the socket with it instead of
	// sending Identified (when the Identify message is valid).
	identifiedCode websocket.StatusCode
	// dropAfterIdentified closes the socket right after Identified.
	dropAfterIdentified bool
	// handle answers a request; nil means defaultHandle.
	handle func(id any, typ string, data map[string]any, send sendFunc)

	mu       sync.Mutex
	identify map[string]any   // the last Identify message's d
	requests []map[string]any // every Request message's d
}

func (f *fakeOBS) start(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func (f *fakeOBS) serve(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"obswebsocket.json"}})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	ctx := r.Context()
	send := func(op int, d any) {
		data, _ := json.Marshal(map[string]any{"op": op, "d": d})
		conn.Write(ctx, websocket.MessageText, data)
	}
	recv := func() (int, map[string]any) {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return -1, nil
		}
		var m struct {
			Op int            `json:"op"`
			D  map[string]any `json:"d"`
		}
		json.Unmarshal(data, &m)
		return m.Op, m.D
	}

	if f.dropAfterAccept {
		return
	}
	switch {
	case f.helloRaw != "":
		conn.Write(ctx, websocket.MessageText, []byte(f.helloRaw))
	case f.noAuth:
		send(0, map[string]any{"rpcVersion": 1})
	default:
		send(0, map[string]any{"rpcVersion": 1, "authentication": map[string]string{"salt": fakeSalt, "challenge": fakeChallenge}})
	}
	send(5, map[string]any{"eventType": "BeforeHello"}) // events are skipped
	op, d := recv()
	if op != 1 {
		return
	}
	f.mu.Lock()
	f.identify = d
	f.mu.Unlock()
	if !f.noAuth && d["authentication"] != authString(f.password, fakeSalt, fakeChallenge) {
		conn.Close(4009, "Authentication failed.")
		return
	}
	if f.identifiedCode != 0 {
		conn.Close(f.identifiedCode, "nope")
		return
	}
	send(2, map[string]any{"negotiatedRpcVersion": 1})
	if f.dropAfterIdentified {
		return
	}

	handle := f.handle
	if handle == nil {
		handle = defaultHandle
	}
	for {
		op, d := recv()
		if op != 6 {
			return
		}
		f.mu.Lock()
		f.requests = append(f.requests, d)
		f.mu.Unlock()
		send(5, map[string]any{"eventType": "Noise"})
		data, _ := d["requestData"].(map[string]any)
		typ, _ := d["requestType"].(string)
		handle(d["requestId"], typ, data, send)
	}
}

func (f *fakeOBS) lastRequest(t *testing.T) map[string]any {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		t.Fatal("OBS received no request")
	}
	return f.requests[len(f.requests)-1]
}

func okStatus() map[string]any { return map[string]any{"result": true, "code": 100} }

func respond(send sendFunc, id any, responseData any) {
	m := map[string]any{"requestId": id, "requestStatus": okStatus()}
	if responseData != nil {
		m["responseData"] = responseData
	}
	send(7, m)
}

func fail(send sendFunc, id any, code int, comment string) {
	send(7, map[string]any{"requestId": id, "requestStatus": map[string]any{"result": false, "code": code, "comment": comment}})
}

func jpegData(payload string) string {
	return "data:image/jpg;base64," + base64.StdEncoding.EncodeToString([]byte(payload))
}

// defaultHandle serves GetInputList (one "LiveSplit One" input) and
// GetSourceScreenshot ("JPEGDATA" for that source, code 600 otherwise).
func defaultHandle(id any, typ string, data map[string]any, send sendFunc) {
	switch typ {
	case "GetInputList":
		respond(send, id, map[string]any{"inputs": []map[string]string{{"inputName": "LiveSplit One"}}})
	case "GetSourceScreenshot":
		if data["sourceName"] != "LiveSplit One" {
			fail(send, id, 600, "No source was found by the name of `"+data["sourceName"].(string)+"`.")
			return
		}
		respond(send, id, map[string]string{"imageData": jpegData("JPEGDATA")})
	default:
		fail(send, id, 204, "Unknown request type")
	}
}
