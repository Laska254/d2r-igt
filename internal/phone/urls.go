package phone

import "net"

// URLs returns the addresses a phone opens the Phone View at, for a server
// listening on listen with the given token: http://<host>:<port>/<token>/.
// When listen has a specific IP, that IP is the only host. When it listens on
// every address (0.0.0.0 or ::), the hosts are the private IPv4 addresses
// among interfaces (as net.InterfaceAddrs gives them), in their order;
// loopback, link-local, public and IPv6 addresses are left out. It returns
// none when no address fits.
func URLs(listen net.Addr, interfaces []net.Addr, token string) []string {
	return nil
}
