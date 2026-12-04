package main

import (
	"context"
	"log/slog"
	"net"

	"github.com/Laska254/d2r-igt/internal/phone"
)

// newPhoneView returns the Phone View for cfg: its token kept in
// configHome/d2r-igt (phone.LoadToken), OBS's WebSocket settings read on
// every connect from configHome/obs-studio (obsws.ReadSettings), the source
// from -obs-source, and log. configHome is the user's config folder
// (os.UserConfigDir).
func newPhoneView(log *slog.Logger, cfg config, configHome string) (*phone.View, error) {
	return nil, nil
}

// startPhoneView serves the Phone View on cfg.phone until ctx is done and
// logs the address(es) a phone opens, from phone.URLs with the addresses
// interfaceAddrs gives (net.InterfaceAddrs); with none it warns and logs the
// token's path. It does nothing when cfg.phone is empty. It returns an error
// when the user's config folder is unknown, the token cannot be kept or
// cfg.phone cannot be listened on; the listener is open when it returns.
// wait blocks until the server has stopped, so callers cancel ctx first.
func startPhoneView(ctx context.Context, log *slog.Logger, cfg config, interfaceAddrs func() ([]net.Addr, error)) (wait func(), err error) {
	return func() {}, nil
}
