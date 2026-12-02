package obsws

import (
	"context"
	"errors"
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
func (e *RequestError) Error() string { return "" }

// Settings is how to reach OBS's WebSocket server.
type Settings struct {
	URL      string // e.g. ws://127.0.0.1:4455
	Password string // empty when authentication is off
	Enabled  bool   // as configured in OBS; informational
}

// ReadSettings reads OBS's obs-websocket configuration from
// configDir/plugin_config/obs-websocket/config.json. The port defaults to
// 4455; the password is only set when auth_required is true.
func ReadSettings(configDir string) (Settings, error) { return Settings{}, nil }

// Client is a connection to OBS. Requests are sent one at a time.
type Client struct{}

// Dial connects to OBS and logs in (Hello, Identify, Identified).
func Dial(ctx context.Context, s Settings) (*Client, error) { return nil, nil }

// Request sends a request and decodes its response data into into.
func (c *Client) Request(ctx context.Context, requestType string, data, into any) error {
	return nil
}

// FindInput returns the name of the first input of the given kind.
func (c *Client) FindInput(ctx context.Context, kind string) (string, error) { return "", nil }

// Screenshot returns a JPEG (quality 85) of the named source at its own size.
func (c *Client) Screenshot(ctx context.Context, source string) ([]byte, error) { return nil, nil }

// Close closes the connection.
func (c *Client) Close() error { return nil }

func authString(password, salt, challenge string) string { return "" }
