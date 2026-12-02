package obsws

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/coder/websocket"
)

// ErrWrongPassword is returned by Dial when OBS rejects the WebSocket password.
var ErrWrongPassword = errors.New("OBS rejected the WebSocket password")

// ErrNoInput is returned by FindInput when OBS has no input of the kind.
var ErrNoInput = errors.New("no such source in OBS")

// RequestError is returned by Request when OBS answers with result=false.
type RequestError struct {
	Type    string // the request type, e.g. GetSourceScreenshot
	Code    int    // OBS's request status code
	Comment string // OBS's request status comment
}

// Error reads "<Type> failed (code <Code>): <Comment>".
func (e *RequestError) Error() string {
	return fmt.Sprintf("%s failed (code %d): %s", e.Type, e.Code, e.Comment)
}

// Settings is how to reach OBS's WebSocket server.
type Settings struct {
	URL      string // e.g. ws://127.0.0.1:4455
	Password string // empty when authentication is off
	Enabled  bool   // as configured in OBS; informational
}

// ReadSettings reads OBS's own obs-websocket configuration from
// configDir (normally ~/.config/obs-studio).
func ReadSettings(configDir string) (Settings, error) {
	data, err := os.ReadFile(filepath.Join(configDir, "plugin_config", "obs-websocket", "config.json"))
	if err != nil {
		return Settings{}, err
	}
	var c struct {
		Enabled      bool   `json:"server_enabled"`
		Port         int    `json:"server_port"`
		AuthRequired bool   `json:"auth_required"`
		Password     string `json:"server_password"`
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return Settings{}, fmt.Errorf("obs-websocket config: %w", err)
	}
	if c.Port == 0 {
		c.Port = 4455
	}
	s := Settings{URL: "ws://127.0.0.1:" + strconv.Itoa(c.Port), Enabled: c.Enabled}
	if c.AuthRequired {
		s.Password = c.Password
	}
	return s, nil
}

// Client is a connection to OBS. Requests are sent one at a time. A context
// that ends during a request closes the connection: the Client is then dead
// and the caller dials again.
type Client struct {
	mu   sync.Mutex
	conn *websocket.Conn
	next int
}

// authFailedCode is the close code OBS uses when authentication fails.
const authFailedCode websocket.StatusCode = 4009

type message struct {
	Op int             `json:"op"`
	D  json.RawMessage `json:"d"`
}

// Dial connects and logs in.
func Dial(ctx context.Context, s Settings) (*Client, error) {
	conn, _, err := websocket.Dial(ctx, s.URL, &websocket.DialOptions{
		Subprotocols: []string{"obswebsocket.json"},
	})
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(64 << 20) // screenshots are large
	c := &Client{conn: conn}
	if err := c.identify(ctx, s.Password); err != nil {
		conn.CloseNow()
		return nil, err
	}
	return c, nil
}

func (c *Client) identify(ctx context.Context, password string) error {
	var hello struct {
		Authentication *struct {
			Challenge string `json:"challenge"`
			Salt      string `json:"salt"`
		} `json:"authentication"`
	}
	if err := c.read(ctx, 0, &hello); err != nil {
		return fmt.Errorf("hello: %w", err)
	}
	identify := map[string]any{"rpcVersion": 1, "eventSubscriptions": 0}
	if a := hello.Authentication; a != nil {
		identify["authentication"] = authString(password, a.Salt, a.Challenge)
	}
	err := c.write(ctx, 1, identify)
	if err == nil {
		err = c.read(ctx, 2, nil)
	}
	if err != nil {
		if websocket.CloseStatus(err) == authFailedCode {
			return ErrWrongPassword
		}
		return fmt.Errorf("identify: %w", err)
	}
	return nil
}

// authString is base64(sha256(base64(sha256(password+salt)) + challenge)).
func authString(password, salt, challenge string) string {
	secret := sha256.Sum256([]byte(password + salt))
	auth := sha256.Sum256([]byte(base64.StdEncoding.EncodeToString(secret[:]) + challenge))
	return base64.StdEncoding.EncodeToString(auth[:])
}

func (c *Client) write(ctx context.Context, op int, d any) error {
	data, err := json.Marshal(map[string]any{"op": op, "d": d})
	if err != nil {
		return err
	}
	return c.conn.Write(ctx, websocket.MessageText, data)
}

// read waits for a message with the given op, skipping others.
func (c *Client) read(ctx context.Context, op int, into any) error {
	for {
		_, data, err := c.conn.Read(ctx)
		if err != nil {
			return err
		}
		var m message
		if err := json.Unmarshal(data, &m); err != nil {
			return err
		}
		if m.Op != op {
			continue
		}
		if into == nil {
			return nil
		}
		return json.Unmarshal(m.D, into)
	}
}

// Request sends a request and decodes its response data into into. When ctx is
// cancelled or expires, the connection is closed: later requests fail and the
// caller dials again.
func (c *Client) Request(ctx context.Context, requestType string, data, into any) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.next++
	id := strconv.Itoa(c.next)
	req := map[string]any{"requestType": requestType, "requestId": id}
	if data != nil {
		req["requestData"] = data
	}
	if err := c.write(ctx, 6, req); err != nil {
		return err
	}
	for {
		var resp struct {
			RequestID     string `json:"requestId"`
			RequestStatus struct {
				Result  bool   `json:"result"`
				Code    int    `json:"code"`
				Comment string `json:"comment"`
			} `json:"requestStatus"`
			ResponseData json.RawMessage `json:"responseData"`
		}
		if err := c.read(ctx, 7, &resp); err != nil {
			return err
		}
		if resp.RequestID != id {
			continue
		}
		if !resp.RequestStatus.Result {
			return &RequestError{Type: requestType, Code: resp.RequestStatus.Code, Comment: resp.RequestStatus.Comment}
		}
		if into == nil || len(resp.ResponseData) == 0 {
			return nil
		}
		return json.Unmarshal(resp.ResponseData, into)
	}
}

// FindInput returns the name of the first input of the given kind.
func (c *Client) FindInput(ctx context.Context, kind string) (string, error) {
	var r struct {
		Inputs []struct {
			Name string `json:"inputName"`
		} `json:"inputs"`
	}
	if err := c.Request(ctx, "GetInputList", map[string]any{"inputKind": kind}, &r); err != nil {
		return "", err
	}
	if len(r.Inputs) == 0 {
		return "", fmt.Errorf("%w of kind %s", ErrNoInput, kind)
	}
	return r.Inputs[0].Name, nil
}

// Screenshot returns a JPEG image of the named source at its own size.
func (c *Client) Screenshot(ctx context.Context, source string) ([]byte, error) {
	var r struct {
		ImageData string `json:"imageData"`
	}
	err := c.Request(ctx, "GetSourceScreenshot", map[string]any{
		"sourceName":              source,
		"imageFormat":             "jpg",
		"imageCompressionQuality": 85,
	}, &r)
	if err != nil {
		return nil, err
	}
	_, b64, ok := strings.Cut(r.ImageData, ",")
	if !ok {
		return nil, errors.New("screenshot: unexpected image data")
	}
	return base64.StdEncoding.DecodeString(b64)
}

// Close closes the connection.
func (c *Client) Close() error {
	return c.conn.Close(websocket.StatusNormalClosure, "")
}
