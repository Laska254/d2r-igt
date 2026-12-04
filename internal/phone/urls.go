package phone

import (
	"net"
	"strconv"
)

// URLs returns the addresses a phone opens the Phone View at, for a server
// listening on listen with the given token: http://<host>:<port>/<token>/.
// When listen has a specific IP, that IP is the only host. When it listens on
// every address (0.0.0.0 or ::), the hosts are the private IPv4 addresses
// among interfaces (as net.InterfaceAddrs gives them), in their order;
// loopback, link-local, public and IPv6 addresses are left out. It returns
// none when no address fits.
func URLs(listen net.Addr, interfaces []net.Addr, token string) []string {
	address, ok := listen.(*net.TCPAddr)
	if !ok {
		return nil
	}
	hosts := []net.IP{address.IP}
	if len(address.IP) == 0 || address.IP.IsUnspecified() {
		hosts = privateIPv4(interfaces)
	}
	var urls []string
	for _, host := range hosts {
		urls = append(urls, "http://"+net.JoinHostPort(host.String(), strconv.Itoa(address.Port))+"/"+token+"/")
	}
	return urls
}

// privateIPv4 returns the IPv4 addresses on local networks among interfaces.
func privateIPv4(interfaces []net.Addr) []net.IP {
	var found []net.IP
	for _, address := range interfaces {
		var ip net.IP
		switch address := address.(type) {
		case *net.IPNet:
			ip = address.IP
		case *net.IPAddr:
			ip = address.IP
		}
		if ip.To4() != nil && ip.IsPrivate() {
			found = append(found, ip)
		}
	}
	return found
}
