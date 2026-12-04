package phone

import (
	"net"
	"slices"
	"testing"
)

func ipNet(t *testing.T, cidr string) net.Addr {
	t.Helper()
	ip, network, err := net.ParseCIDR(cidr)
	if err != nil {
		t.Fatal(err)
	}
	network.IP = ip
	return network
}

func TestURLs(t *testing.T) {
	interfaces := []net.Addr{
		ipNet(t, "127.0.0.1/8"),
		ipNet(t, "192.168.1.5/24"),
		ipNet(t, "::1/128"),
		ipNet(t, "fe80::1/64"),
		ipNet(t, "fd00::5/64"),
		ipNet(t, "10.0.0.2/8"),
		ipNet(t, "169.254.3.4/16"),
		ipNet(t, "8.8.8.8/32"),
		&net.IPAddr{IP: net.ParseIP("172.16.0.3")},
		&net.IPAddr{IP: net.ParseIP("2001:db8::1")},
	}
	lan := []string{
		"http://192.168.1.5:16841/tok/",
		"http://10.0.0.2:16841/tok/",
		"http://172.16.0.3:16841/tok/",
	}
	tests := []struct {
		name       string
		listen     net.Addr
		interfaces []net.Addr
		want       []string
	}{
		{"every IPv4 address", &net.TCPAddr{IP: net.IPv4zero, Port: 16841}, interfaces, lan},
		{"every address, no IP", &net.TCPAddr{Port: 16841}, interfaces, lan},
		{"every IPv6 address", &net.TCPAddr{IP: net.IPv6unspecified, Port: 16841}, interfaces, lan},
		{"one LAN address", &net.TCPAddr{IP: net.ParseIP("192.168.1.5"), Port: 16841}, interfaces, []string{"http://192.168.1.5:16841/tok/"}},
		{"loopback", &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 9}, interfaces, []string{"http://127.0.0.1:9/tok/"}},
		{"one IPv6 address", &net.TCPAddr{IP: net.ParseIP("fd00::5"), Port: 16841}, nil, []string{"http://[fd00::5]:16841/tok/"}},
		{"no LAN address", &net.TCPAddr{IP: net.IPv4zero, Port: 16841}, []net.Addr{ipNet(t, "127.0.0.1/8"), ipNet(t, "8.8.8.8/32")}, nil},
		{"no interface", &net.TCPAddr{Port: 16841}, nil, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := URLs(test.listen, test.interfaces, "tok")
			if !slices.Equal(got, test.want) {
				t.Errorf("URLs(%v) = %q, want %q", test.listen, got, test.want)
			}
		})
	}
}
