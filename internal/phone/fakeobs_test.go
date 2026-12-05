package phone

import (
	"bufio"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const (
	fakeSalt      = "salt123"
	fakeChallenge = "challenge456"
	// websocketGUID is RFC 6455's key suffix for Sec-WebSocket-Accept.
	websocketGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
)

// fakeOBS imitates obs-websocket 5 behind a small hand-written WebSocket
// server (RFC 6455: handshake, text, close and ping frames), so the tests
// drive the real obsws.Client without importing a WebSocket module (A6).
// Zero fields give the normal behaviour: no authentication, one input
// "LiveSplit One", and screenshots of it holding image.
type fakeOBS struct {
	// password, when set, makes Hello ask for authentication; a wrong one
	// is closed with code 4009 as OBS does.
	password string

	mu sync.Mutex
	// inputs answers GetInputList; nil means {"LiveSplit One"}.
	inputs []string
	// image is the screenshot's JPEG bytes; nil means "JPEG1".
	image []byte
	// imageData, when set, is sent verbatim as the screenshot's imageData.
	imageData *string
	// screenshotFail, when set, fails GetSourceScreenshot with code 600 and
	// this comment.
	screenshotFail string
	// hang leaves GetSourceScreenshot unanswered.
	hang bool
	// drop closes the connection instead of answering the next request.
	drop bool

	connections int
	requests    []fakeRequest
	conns       []net.Conn
}

// fakeRequest is one request OBS received.
type fakeRequest struct {
	kind string
	data map[string]any
}

// start serves the fake on a local port and returns its ws:// URL.
func (obs *fakeOBS) start(t testing.TB) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(obs.serve))
	t.Cleanup(func() {
		server.Close()
		obs.mu.Lock()
		defer obs.mu.Unlock()
		for _, conn := range obs.conns {
			conn.Close()
		}
	})
	return "ws" + strings.TrimPrefix(server.URL, "http")
}

// set changes the fake's behaviour under its lock.
func (obs *fakeOBS) set(change func(obs *fakeOBS)) {
	obs.mu.Lock()
	defer obs.mu.Unlock()
	change(obs)
}

// connectionCount returns how many WebSocket connections OBS accepted.
func (obs *fakeOBS) connectionCount() int {
	obs.mu.Lock()
	defer obs.mu.Unlock()
	return obs.connections
}

// count returns how many requests of the kind OBS received.
func (obs *fakeOBS) count(kind string) int {
	obs.mu.Lock()
	defer obs.mu.Unlock()
	total := 0
	for _, request := range obs.requests {
		if request.kind == kind {
			total++
		}
	}
	return total
}

// last returns the data of the last request of the kind.
func (obs *fakeOBS) last(t *testing.T, kind string) map[string]any {
	t.Helper()
	obs.mu.Lock()
	defer obs.mu.Unlock()
	for index := len(obs.requests) - 1; index >= 0; index-- {
		if obs.requests[index].kind == kind {
			return obs.requests[index].data
		}
	}
	t.Fatalf("OBS received no %s request", kind)
	return nil
}

func (obs *fakeOBS) serve(writer http.ResponseWriter, request *http.Request) {
	key := request.Header.Get("Sec-WebSocket-Key")
	if !strings.EqualFold(request.Header.Get("Upgrade"), "websocket") || key == "" {
		http.Error(writer, "not a WebSocket request", http.StatusBadRequest)
		return
	}
	conn, buffered, err := http.NewResponseController(writer).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	obs.mu.Lock()
	obs.connections++
	obs.conns = append(obs.conns, conn)
	obs.mu.Unlock()

	sum := sha1.Sum([]byte(key + websocketGUID))
	fmt.Fprintf(buffered, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\nSec-WebSocket-Protocol: obswebsocket.json\r\n\r\n",
		base64.StdEncoding.EncodeToString(sum[:]))
	if buffered.Flush() != nil {
		return
	}
	obs.session(&fakeSocket{reader: buffered.Reader, writer: buffered.Writer})
}

// session speaks obs-websocket 5: Hello, Identify, Identified, then requests.
func (obs *fakeOBS) session(socket *fakeSocket) {
	hello := map[string]any{"rpcVersion": 1}
	if obs.password != "" {
		hello["authentication"] = map[string]string{"salt": fakeSalt, "challenge": fakeChallenge}
	}
	socket.send(0, hello)
	socket.send(5, map[string]any{"eventType": "Noise"}) // events are skipped
	operation, identify := socket.receive()
	if operation != 1 {
		return
	}
	if obs.password != "" && identify["authentication"] != fakeAuthString(obs.password) {
		socket.close(4009, "Authentication failed.")
		return
	}
	socket.send(2, map[string]any{"negotiatedRpcVersion": 1})
	for {
		operation, message := socket.receive()
		if operation != 6 {
			return
		}
		kind, _ := message["requestType"].(string)
		data, _ := message["requestData"].(map[string]any)
		obs.mu.Lock()
		obs.requests = append(obs.requests, fakeRequest{kind: kind, data: data})
		drop := obs.drop
		obs.drop = false
		hang := obs.hang && kind == "GetSourceScreenshot"
		obs.mu.Unlock()
		if drop {
			return
		}
		if hang {
			continue
		}
		socket.send(5, map[string]any{"eventType": "Noise"})
		socket.send(7, obs.answer(message["requestId"], kind))
	}
}

// answer is OBS's response to one request.
func (obs *fakeOBS) answer(id any, kind string) map[string]any {
	obs.mu.Lock()
	defer obs.mu.Unlock()
	ok := map[string]any{"result": true, "code": 100}
	switch kind {
	case "GetInputList":
		names := obs.inputs
		if names == nil {
			names = []string{"LiveSplit One"}
		}
		inputs := []map[string]string{}
		for _, name := range names {
			inputs = append(inputs, map[string]string{"inputName": name, "inputKind": SourceKind})
		}
		return map[string]any{"requestId": id, "requestStatus": ok, "responseData": map[string]any{"inputs": inputs}}
	case "GetSourceScreenshot":
		if obs.screenshotFail != "" {
			return map[string]any{"requestId": id, "requestStatus": map[string]any{"result": false, "code": 600, "comment": obs.screenshotFail}}
		}
		imageData := jpegData(obs.image)
		if obs.imageData != nil {
			imageData = *obs.imageData
		}
		return map[string]any{"requestId": id, "requestStatus": ok, "responseData": map[string]any{"imageData": imageData}}
	}
	return map[string]any{"requestId": id, "requestStatus": map[string]any{"result": false, "code": 204, "comment": "Unknown request type"}}
}

// jpegData is how OBS sends a JPEG: a data URL; nil image means "JPEG1".
func jpegData(image []byte) string {
	if image == nil {
		image = []byte("JPEG1")
	}
	return "data:image/jpg;base64," + base64.StdEncoding.EncodeToString(image)
}

// fakeAuthString is obs-websocket's authentication string for password.
func fakeAuthString(password string) string {
	secret := sha256.Sum256([]byte(password + fakeSalt))
	auth := sha256.Sum256([]byte(base64.StdEncoding.EncodeToString(secret[:]) + fakeChallenge))
	return base64.StdEncoding.EncodeToString(auth[:])
}

// fakeSocket reads and writes WebSocket frames on a hijacked connection.
type fakeSocket struct {
	reader *bufio.Reader
	writer *bufio.Writer
}

// send writes one obs-websocket message.
func (socket *fakeSocket) send(operation int, data any) {
	payload, _ := json.Marshal(map[string]any{"op": operation, "d": data})
	socket.writeFrame(0x1, payload)
}

// close sends a close frame with code and reason.
func (socket *fakeSocket) close(code uint16, reason string) {
	payload := binary.BigEndian.AppendUint16(nil, code)
	socket.writeFrame(0x8, append(payload, reason...))
}

// receive returns the next obs-websocket message, answering pings and
// closes on the way; -1 when the connection ended.
func (socket *fakeSocket) receive() (int, map[string]any) {
	for {
		opcode, payload, err := socket.readFrame()
		if err != nil {
			return -1, nil
		}
		switch opcode {
		case 0x8:
			socket.writeFrame(0x8, payload)
			return -1, nil
		case 0x9:
			socket.writeFrame(0xA, payload)
		case 0x1:
			var message struct {
				Operation int            `json:"op"`
				Data      map[string]any `json:"d"`
			}
			if json.Unmarshal(payload, &message) != nil {
				return -1, nil
			}
			return message.Operation, message.Data
		}
	}
}

// readFrame reads one (masked, client-to-server) frame.
func (socket *fakeSocket) readFrame() (opcode byte, payload []byte, err error) {
	var head [2]byte
	if _, err := io.ReadFull(socket.reader, head[:]); err != nil {
		return 0, nil, err
	}
	opcode = head[0] & 0x0f
	length := uint64(head[1] & 0x7f)
	switch length {
	case 126:
		var extended [2]byte
		if _, err := io.ReadFull(socket.reader, extended[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(extended[:]))
	case 127:
		var extended [8]byte
		if _, err := io.ReadFull(socket.reader, extended[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(extended[:])
	}
	var mask [4]byte
	masked := head[1]&0x80 != 0
	if masked {
		if _, err := io.ReadFull(socket.reader, mask[:]); err != nil {
			return 0, nil, err
		}
	}
	payload = make([]byte, length)
	if _, err := io.ReadFull(socket.reader, payload); err != nil {
		return 0, nil, err
	}
	if masked {
		for index := range payload {
			payload[index] ^= mask[index%4]
		}
	}
	return opcode, payload, nil
}

// writeFrame writes one unmasked, final frame.
func (socket *fakeSocket) writeFrame(opcode byte, payload []byte) {
	header := []byte{0x80 | opcode}
	switch length := len(payload); {
	case length < 126:
		header = append(header, byte(length))
	case length <= 0xffff:
		header = binary.BigEndian.AppendUint16(append(header, 126), uint16(length))
	default:
		header = binary.BigEndian.AppendUint64(append(header, 127), uint64(length))
	}
	socket.writer.Write(header)
	socket.writer.Write(payload)
	socket.writer.Flush()
}
