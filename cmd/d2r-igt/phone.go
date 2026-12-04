package main

import (
	"context"
	"fmt"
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

// newPhoneView returns the Phone View for cfg: its token kept in
// configHome/d2r-igt (phone.LoadToken), OBS's WebSocket settings read on
// every connect from configHome/obs-studio (obsws.ReadSettings), the source
// from -obs-source, and log. configHome is the user's config folder
// (os.UserConfigDir).
func newPhoneView(log *slog.Logger, cfg config, configHome string) (*phone.View, error) {
	token, err := phone.LoadToken(filepath.Join(configHome, "d2r-igt"))
	if err != nil {
		return nil, err
	}
	return &phone.View{
		Token:  token,
		Source: cfg.obsSource,
		Settings: func() (obsws.Settings, error) {
			return obsws.ReadSettings(filepath.Join(configHome, "obs-studio"))
		},
		Log: log,
	}, nil
}

// startPhoneView serves the Phone View on cfg.phone until ctx is done and
// logs the address(es) a phone opens, from phone.URLs with the addresses
// interfaceAddrs gives (net.InterfaceAddrs); with none it warns and logs the
// token's path. It does nothing when cfg.phone is empty. It returns an error
// when the user's config folder is unknown, the token cannot be kept or
// cfg.phone cannot be listened on; the listener is open when it returns.
// wait blocks until the server has stopped, so callers cancel ctx first.
func startPhoneView(ctx context.Context, log *slog.Logger, cfg config, interfaceAddrs func() ([]net.Addr, error)) (wait func(), err error) {
	if cfg.phone == "" {
		return func() {}, nil
	}
	configHome, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("Phone View: %w", err)
	}
	view, err := newPhoneView(log, cfg, configHome)
	if err != nil {
		return nil, fmt.Errorf("Phone View: %w", err)
	}
	listener, err := net.Listen("tcp", cfg.phone)
	if err != nil {
		return nil, fmt.Errorf("Phone View: %w", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		servePhoneView(ctx, log, view, listener)
	}()
	logPhoneURLs(log, listener.Addr(), view.Token, interfaceAddrs)
	return func() { <-done }, nil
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

// logPhoneURLs logs where a phone opens the Phone View served on listen.
func logPhoneURLs(log *slog.Logger, listen net.Addr, token string, interfaceAddrs func() ([]net.Addr, error)) {
	addresses, err := interfaceAddrs()
	urls := phone.URLs(listen, addresses, token)
	for _, url := range urls {
		log.Info("Phone View: open this address on your phone", "url", url)
	}
	if len(urls) > 0 {
		return
	}
	attributes := []any{"listen", listen.String(), "path", "/" + token + "/"}
	if err != nil {
		attributes = append(attributes, "err", err)
	}
	log.Warn("Phone View: no LAN address found; open the path at this computer's address", attributes...)
}
