package phone

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Laska254/d2r-igt/internal/obsws"
)

// SourceKind is the OBS input kind of the LiveSplit One plugin: the Phone
// View shows the first source of this kind when View.Source is empty.
const SourceKind = "livesplit-one"

const (
	// refreshEvery is how often the page asks for a new frame, from the start
	// of one request to the start of the next: about 10 a second. The rate is
	// set here only; the page and reuseFor follow it.
	refreshEvery = 100 * time.Millisecond
	// retryEvery is how often the page asks again after an error or a lost
	// connection.
	retryEvery = time.Second
	// reuseFor is how long a screenshot is served again: phones asking
	// together share one, and one phone gets a new one on every request, even
	// when its requests arrive up to half an interval early.
	reuseFor = refreshEvery / 2
	// errorBackOff is how long OBS is left alone after an error.
	errorBackOff = 2 * time.Second
	// obsTimeout bounds connecting to OBS and taking one screenshot.
	obsTimeout = 3 * time.Second
	// minWidth and maxWidth are the imageWidth range obs-websocket accepts
	// for GetSourceScreenshot.
	minWidth = 8
	maxWidth = 4096
	// jpegQuality keeps the Timer's text sharp at a small size.
	jpegQuality = 85
)

//go:embed page.html
var pageSource string

// page is page.html with the intervals its script asks at, in milliseconds.
var page = []byte(strings.NewReplacer(
	"__REFRESH_EVERY_MS__", strconv.FormatInt(refreshEvery.Milliseconds(), 10),
	"__RETRY_EVERY_MS__", strconv.FormatInt(retryEvery.Milliseconds(), 10),
).Replace(pageSource))

// View serves the Phone View, read-only, to clients on the local network
// (loopback, private or link-local addresses) that ask for it by IP address,
// localhost or a .local name; every other request gets 404:
//
//   - GET / is the page a phone opens;
//   - GET /frame.jpg is a screenshot of the Timer's OBS source,
//     scaled to the width the page asks for (?width=), reused for half the
//     page's interval, with an ETag so an unchanged picture is answered with
//     304;
//   - every other path is 404.
//
// OBS is connected on the first frame, not before, and the connection is kept.
// After an error the same error is answered for 2 s without asking OBS again.
type View struct {
	// Source is the OBS source to show; empty means the first source of
	// kind SourceKind.
	Source string
	// Settings says how to reach OBS's WebSocket server. It is called on
	// every connect, so OBS settings changed while d2r-igt runs are used.
	Settings func() (obsws.Settings, error)
	// Log receives a warning when the Timer cannot be shown, once per
	// distinct error, and a line when it can be shown again.
	Log *slog.Logger

	// now is the clock; nil means time.Now.
	now func() time.Time
	// timeout bounds one exchange with OBS; zero means obsTimeout.
	timeout time.Duration

	// mu guards the fields below. It is held while OBS is asked, so phones
	// asking at the same time share one screenshot.
	mu     sync.Mutex
	client *obsws.Client // nil when not connected
	source string        // the OBS source shown on client
	// frames holds the last screenshot of each width asked for.
	frames map[int]frame
	// failure is the last error, nil once a screenshot worked again.
	failure  error
	failedAt time.Time
}

// frame is one screenshot of the Timer.
type frame struct {
	image []byte
	etag  string
	taken time.Time
}

// ServeHTTP serves the page, the frame, or 404.
func (view *View) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	if !isLocalClient(request.RemoteAddr) || !isAllowedHost(request.Host) {
		http.NotFound(writer, request)
		return
	}
	var serve func(http.ResponseWriter, *http.Request)
	switch request.URL.Path {
	case "/":
		serve = servePage
	case "/frame.jpg":
		serve = view.serveFrame
	default:
		http.NotFound(writer, request)
		return
	}
	if request.Method != http.MethodGet && request.Method != http.MethodHead {
		writer.Header().Set("Allow", "GET, HEAD")
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	serve(writer, request)
}

// isLocalClient reports whether remoteAddress, the ip:port of a connection, is
// on this computer or its local network. Forwarding headers are never asked:
// any client can send them.
func isLocalClient(remoteAddress string) bool {
	client, err := netip.ParseAddrPort(remoteAddress)
	if err != nil {
		return false
	}
	address := client.Addr().Unmap()
	return address.IsLoopback() || address.IsPrivate() || address.IsLinkLocalUnicast()
}

// isAllowedHost reports whether host, with or without a port, is an IP address,
// localhost or a .local name. Any other name may be a web page's own, pointed at
// this computer to read the Phone View (DNS rebinding).
func isAllowedHost(host string) bool {
	if bracketed, found := strings.CutPrefix(host, "["); found {
		literal, port, closed := strings.Cut(bracketed, "]")
		address, err := netip.ParseAddr(literal)
		return closed && (port == "" || strings.HasPrefix(port, ":")) && err == nil && address.Is6() && address.Zone() == ""
	}
	name, port, _ := strings.Cut(host, ":")
	if strings.Contains(port, ":") {
		return false
	}
	// Not strings.EqualFold, which also takes letters such as "ſ" for "s".
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	if _, err := netip.ParseAddr(name); err == nil {
		return true
	}
	return name == "localhost" || strings.HasSuffix(name, ".local")
}

// Close closes the connection to OBS, if there is one. Call it once the
// server that uses the View has stopped.
func (view *View) Close() {
	view.mu.Lock()
	defer view.mu.Unlock()
	view.disconnect()
}

// servePage writes the page. A failed write means the phone is gone.
func servePage(writer http.ResponseWriter, _ *http.Request) {
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer.Header().Set("Cache-Control", "no-cache")
	_, _ = writer.Write(page)
}

// serveFrame writes the screenshot, 304 when the phone has it already, or 503
// with the reason there is none.
func (view *View) serveFrame(writer http.ResponseWriter, request *http.Request) {
	writer.Header().Set("Cache-Control", "no-cache")
	shot, err := view.current(request.Context(), requestedWidth(request))
	if err != nil {
		http.Error(writer, err.Error(), http.StatusServiceUnavailable)
		return
	}
	writer.Header().Set("ETag", shot.etag)
	if request.Header.Get("If-None-Match") == shot.etag {
		writer.WriteHeader(http.StatusNotModified)
		return
	}
	writer.Header().Set("Content-Type", "image/jpeg")
	_, _ = writer.Write(shot.image) // a failed write means the phone is gone
}

// requestedWidth is ?width= within what OBS accepts, or 0 (the source's own
// size) when it is missing or not a positive integer.
func requestedWidth(request *http.Request) int {
	width, err := strconv.Atoi(request.URL.Query().Get("width"))
	if err != nil || width <= 0 {
		return 0
	}
	return min(max(width, minWidth), maxWidth)
}

// current returns a screenshot of the given width that is younger than
// reuseFor, taking one when needed.
func (view *View) current(ctx context.Context, width int) (frame, error) {
	view.mu.Lock()
	defer view.mu.Unlock()

	// A phone that gave up while it waited for the lock gets nothing: asking
	// OBS with its ended ctx would drop a connection that works.
	if err := ctx.Err(); err != nil {
		return frame{}, fmt.Errorf("the phone stopped waiting: %w", err)
	}

	now := view.time()
	if view.failure != nil && now.Sub(view.failedAt) < errorBackOff {
		return frame{}, view.failure
	}
	if kept, ok := view.frames[width]; ok && now.Sub(kept.taken) < reuseFor {
		return kept, nil
	}

	timeout := view.timeout
	if timeout == 0 {
		timeout = obsTimeout
	}
	obsContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	image, err := view.screenshot(obsContext, width)
	if err != nil {
		view.disconnect()
		// A phone that gave up says nothing about OBS: no warning, and the
		// next phone asks OBS at once.
		if ctx.Err() == nil {
			view.fail(err)
		}
		return frame{}, err
	}
	if view.failure != nil {
		view.Log.Info("Phone View shows the Timer again", "source", view.source)
		view.failure = nil
	}
	sum := sha256.Sum256(image)
	shot := frame{image: image, etag: `"` + hex.EncodeToString(sum[:16]) + `"`, taken: now}
	view.keep(width, shot)
	return shot, nil
}

// keep stores shot and drops the screenshots too old to be served again, so
// the widths phones ask for do not pile up. view.mu is held.
func (view *View) keep(width int, shot frame) {
	if view.frames == nil {
		view.frames = make(map[int]frame)
	}
	for other, kept := range view.frames {
		if shot.taken.Sub(kept.taken) >= reuseFor {
			delete(view.frames, other)
		}
	}
	view.frames[width] = shot
}

// fail starts the back-off for err and logs it unless it is the error already
// logged. view.mu is held.
func (view *View) fail(err error) {
	if view.failure == nil || view.failure.Error() != err.Error() {
		view.Log.Warn("Phone View cannot show the Timer", "err", err)
	}
	view.failure, view.failedAt = err, view.time()
}

func (view *View) time() time.Time {
	if view.now == nil {
		return time.Now()
	}
	return view.now()
}

// screenshot asks OBS for a JPEG of the Timer's source, connecting first when
// there is no connection. view.mu is held.
func (view *View) screenshot(ctx context.Context, width int) ([]byte, error) {
	if view.client == nil {
		if err := view.connect(ctx); err != nil {
			return nil, err
		}
	}
	data := map[string]any{
		"sourceName":              view.source,
		"imageFormat":             "jpg",
		"imageCompressionQuality": jpegQuality,
	}
	// Without a height OBS keeps the source's aspect ratio.
	if width > 0 {
		data["imageWidth"] = width
	}
	var response struct {
		ImageData string `json:"imageData"`
	}
	if err := view.client.Request(ctx, "GetSourceScreenshot", data, &response); err != nil {
		return nil, fmt.Errorf("screenshot of OBS source %q: %w", view.source, err)
	}
	image, err := decodeDataURL(response.ImageData)
	if err != nil {
		return nil, fmt.Errorf("screenshot of OBS source %q: %w", view.source, err)
	}
	return image, nil
}

// connect dials OBS and finds the source to show. view.mu is held.
func (view *View) connect(ctx context.Context) error {
	settings, err := view.Settings()
	if err != nil {
		return fmt.Errorf("cannot read OBS WebSocket settings: %w", err)
	}
	client, err := obsws.Dial(ctx, settings)
	if err != nil {
		// What OBS's config says never keeps a working server from being
		// used; it only explains why nothing answers.
		if !settings.Enabled && !errors.Is(err, obsws.ErrWrongPassword) {
			return errors.New("OBS's WebSocket server is off (turn it on in OBS: Tools > WebSocket Server Settings)")
		}
		return fmt.Errorf("cannot connect to OBS: %w", err)
	}
	view.client, view.source = client, view.Source
	if view.source == "" {
		view.source, err = client.FindInput(ctx, SourceKind)
		if err != nil {
			return fmt.Errorf("find the LiveSplit One source: %w", err)
		}
	}
	return nil
}

// disconnect drops the connection to OBS. view.mu is held.
func (view *View) disconnect() {
	if view.client == nil {
		return
	}
	_ = view.client.Close() // given up either way; the next frame dials again
	view.client = nil
}

// decodeDataURL returns the picture in a data:<type>;base64,<picture> URL.
func decodeDataURL(dataURL string) ([]byte, error) {
	_, encoded, found := strings.Cut(dataURL, ",")
	if !found {
		return nil, errors.New("OBS sent no image data")
	}
	image, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("OBS sent bad image data: %w", err)
	}
	if len(image) == 0 {
		return nil, errors.New("OBS sent an empty image")
	}
	return image, nil
}
