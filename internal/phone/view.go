package phone

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/Laska254/d2r-igt/internal/obsws"
)

// SourceKind is the OBS input kind of the LiveSplit One plugin: the Phone
// View shows the first source of this kind when View.Source is empty.
const SourceKind = "livesplit-one"

// View serves the Phone View, read-only, under /<Token>/:
//
//   - GET /<Token>/ is the page a phone opens;
//   - GET /<Token>/frame.jpg is a screenshot of the Timer's OBS source,
//     scaled to the width the page asks for (?width=), reused for a second,
//     with an ETag so an unchanged picture is answered with 304;
//   - every other path is 404.
//
// OBS is connected on the first frame, not before, and the connection is kept.
// After an error the same error is answered for 2 s without asking OBS again.
type View struct {
	// Token is the random path segment that keeps the page private.
	Token string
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
}

// ServeHTTP serves the page, the frame, or 404.
func (view *View) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
}
