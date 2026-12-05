package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/Laska254/d2r-igt/internal/obsws"
	"github.com/Laska254/d2r-igt/internal/phone"
)

const (
	// phoneHeaderTimeout is how long a phone has to send a request.
	phoneHeaderTimeout = 5 * time.Second
	// phoneStopTimeout is how long requests in flight have to end when
	// d2r-igt stops.
	phoneStopTimeout = time.Second
)

// newPhoneView returns the Phone View for cfg: OBS's WebSocket settings read
// on every connect from configHome/obs-studio (obsws.ReadSettings), the
// source from -obs-source, and log. configHome is the user's config folder
// (os.UserConfigDir).
func newPhoneView(log *slog.Logger, cfg config, configHome string) *phone.View {
	return &phone.View{
		Source: cfg.obsSource,
		Settings: func() (obsws.Settings, error) {
			return obsws.ReadSettings(filepath.Join(configHome, "obs-studio"))
		},
		Log: log,
	}
}

// startPhoneView serves the Phone View on cfg.phone until ctx is done and
// logs the address(es) a phone opens, from phone.URLs with the addresses
// interfaceAddrs gives (net.InterfaceAddrs); with none it warns. When qr is
// not nil it draws a QR code of each logged address there (phone.WriteQR),
// right after that address is logged. It does nothing when cfg.phone is
// empty. It returns an error when the user's config
// folder is unknown or cfg.phone cannot be listened on; the listener is open
// when it returns. wait blocks until the server has stopped, so callers
// cancel ctx first.
func startPhoneView(ctx context.Context, log *slog.Logger, cfg config, interfaceAddrs func() ([]net.Addr, error), qr io.Writer) (wait func(), err error) {
	if cfg.phone == "" {
		return func() {}, nil
	}
	configHome, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("Phone View: %w", err)
	}
	view := newPhoneView(log, cfg, configHome)
	listener, err := net.Listen("tcp", cfg.phone)
	if err != nil {
		return nil, fmt.Errorf("Phone View: %w", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		servePhoneView(ctx, log, view, listener)
	}()
	logPhoneURLs(log, listener.Addr(), interfaceAddrs, qr)
	return func() { <-done }, nil
}

// qrOut returns stderr when it is a terminal, where a QR code can be
// scanned, and nil otherwise (a log file, a pipe, /dev/null).
func qrOut(stderr io.Writer) io.Writer {
	if file, ok := stderr.(*os.File); ok && isTerminal(file) {
		return file
	}
	return nil
}

// phoneHandler is what servePhoneView serves: a *phone.View.
type phoneHandler interface {
	http.Handler
	// Close lets go of what the handler holds, its connection to OBS.
	Close()
}

// servePhoneView serves view on listener until ctx is done, logs why it
// stopped when that was not ctx, and closes view once the server has stopped.
func servePhoneView(ctx context.Context, log *slog.Logger, view phoneHandler, listener net.Listener) {
	defer view.Close()
	server := &http.Server{
		Handler:           view,
		ReadHeaderTimeout: phoneHeaderTimeout,
		// Requests end with ctx, so none keeps waiting for OBS.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	select {
	case err := <-served:
		log.Error("Phone View server stopped", "err", err)
	case <-ctx.Done():
		stopContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), phoneStopTimeout)
		defer cancel()
		// Close ends whatever Shutdown did not wait out, so neither error
		// says anything.
		_ = server.Shutdown(stopContext)
		_ = server.Close()
		<-served
	}
}

// logPhoneURLs logs where a phone opens the Phone View served on listen, and
// draws a QR code of each address on qr unless it is nil.
func logPhoneURLs(log *slog.Logger, listen net.Addr, interfaceAddrs func() ([]net.Addr, error), qr io.Writer) {
	addresses, err := interfaceAddrs()
	urls := phone.URLs(listen, addresses)
	for _, url := range urls {
		log.Info("Phone View: open this address on your phone", "url", url)
		if qr == nil {
			continue
		}
		if err := phone.WriteQR(qr, url); err != nil {
			log.Warn("Phone View: cannot draw the QR code of the address", "url", url, "err", err)
		}
	}
	if len(urls) > 0 {
		return
	}
	attributes := []any{"listen", listen.String()}
	if err != nil {
		attributes = append(attributes, "err", err)
	}
	log.Warn("Phone View: no LAN address found; open this computer's address on your phone", attributes...)
}
