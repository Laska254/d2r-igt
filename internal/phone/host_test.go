package phone

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

// A web page can make a phone's browser ask a name it owns that resolves to
// the computer (DNS rebinding); the browser then sends that name as the Host.
// Only Hosts no outside site can own are answered: an IP address, localhost,
// or a name ending in .local (mDNS). The port does not count.

// servedHosts are Hosts the Phone View answers.
var servedHosts = []string{
	// IPv4, with and without a port; any address, the client rule is separate
	"192.168.1.10:8080",
	"192.168.1.10",
	"127.0.0.1",
	"127.0.0.1:8080",
	"10.0.0.2:80",
	"8.8.8.8:8080",
	// bracketed IPv6
	"[::1]",
	"[::1]:8080",
	"[fe80::1]:8080",
	"[fd00::5]:8080",
	"[2001:db8::1]:80",
	"[::ffff:192.168.1.10]:8080",
	// localhost, any case, with a trailing dot
	"localhost",
	"localhost:8080",
	"LOCALHOST:8080",
	"LocalHost",
	"localhost.",
	"localhost.:8080",
	"LOCALHOST.:8080",
	// .local names (mDNS), any case, with a trailing dot
	"d2r.local",
	"d2r.local:8080",
	"D2R.LOCAL:8080",
	"my-pc.Local",
	"a.b.local:8080",
	"my-pc.local.",
	"my-pc.local.:8080",
	"MY-PC.LOCAL.",
}

// refusedHosts are Hosts the Phone View answers with 404, never asking OBS.
var refusedHosts = []string{
	"",
	"example.com", // httptest's default Host
	"evil.example",
	"evil.example:8080",
	// look-alikes
	"evil.local.example",
	"evil.local.example:8080",
	"evillocalhost",
	"evillocalhost:8080",
	"notlocal",
	"notlocal:8080",
	"local",
	"local:8080",
	"xlocal",
	"evil.locals",
	"evil.local-x",
	"evil.loca",
	"evil.localhost",
	"localhost.evil.example",
	"localhosts",
	"localhost.example.com:8080",
	"127.0.0.1.evil.example",
	"192.168.1.10.nip.io:8080",
	// more than one trailing dot
	"localhost..",
	"d2r.local..",
	".",
	// the port is not part of the name
	"evil.example:8080.local",
	"evil.example:localhost",
	"evil.example:.local",
	"localhost:8080:8080",
	":8080",
	// not an IP address
	"192.168.1",
	"192.168.1.256:8080",
	"2130706433",
	"0x7f000001",
	// IPv6 only in brackets
	"::1",
	"fe80::1",
	"[::1",
	"::1]",
	"[::1]x",
	"[evil.example]:8080",
	"[evil.example.local",
}

// serveHost serves one request with the given Host from the phone at
// phoneAddr.
func serveHost(t *testing.T, view *View, host, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, target, nil)
	request.RemoteAddr = phoneAddr
	request.Host = host
	recorder := httptest.NewRecorder()
	view.ServeHTTP(recorder, request)
	return recorder
}

func TestHostsAPhoneCanUseAreServed(t *testing.T) {
	for _, host := range servedHosts {
		t.Run(host, func(t *testing.T) {
			test := newHarness(t, &fakeOBS{}, "")
			if got := serveHost(t, test.view, host, http.MethodGet, pagePath); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "frame.jpg") {
				t.Errorf("page with Host %q = %d, want 200 with the page", host, got.Code)
			}
			expectFrame(t, serveHost(t, test.view, host, http.MethodGet, framePath), "JPEG1")
		})
	}
}

// Any other Host is 404 for every method and path, and OBS is never asked:
// an outside site that points its name at the computer gets nothing.
func TestOtherHostsAre404WithoutTouchingOBS(t *testing.T) {
	test := newHarness(t, &fakeOBS{}, "")
	methods := []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodDelete}
	for _, host := range refusedHosts {
		t.Run(host, func(t *testing.T) {
			for _, method := range methods {
				for _, path := range []string{pagePath, framePath, framePath + "?width=390", "/favicon.ico"} {
					recorder := serveHost(t, test.view, host, method, path)
					if recorder.Code != http.StatusNotFound {
						t.Errorf("%s %s with Host %q = %d, want 404", method, path, host, recorder.Code)
					}
					if body := recorder.Body.String(); strings.Contains(body, "<html") || strings.Contains(body, "JPEG1") {
						t.Errorf("%s %s with Host %q shows the Phone View: %q", method, path, host, body)
					}
					if got := recorder.Header().Get("Allow"); got != "" {
						t.Errorf("%s %s with Host %q: Allow = %q, want none: nothing is answered", method, path, host, got)
					}
				}
			}
		})
	}
	if got := test.obs.connectionCount(); got != 0 {
		t.Errorf("OBS connections = %d, want 0", got)
	}
	if got := test.settingsCount(); got != 0 {
		t.Errorf("Settings calls = %d, want 0", got)
	}
}

// Both rules hold: an allowed Host does not open the Phone View to a client
// outside the local network, and a local client with another Host gets 404.
func TestHostAndClientMustBothBeAllowed(t *testing.T) {
	test := newHarness(t, &fakeOBS{}, "")
	for _, host := range []string{"localhost:8080", "d2r.local:8080", "192.168.1.10:8080"} {
		for _, path := range []string{pagePath, framePath} {
			request := httptest.NewRequest(http.MethodGet, path, nil)
			request.RemoteAddr = "8.8.8.8:50000"
			request.Host = host
			recorder := httptest.NewRecorder()
			test.view.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusNotFound {
				t.Errorf("GET %s from 8.8.8.8 with Host %q = %d, want 404", path, host, recorder.Code)
			}
		}
	}
	for _, client := range []string{"127.0.0.1:50000", "[::1]:50000", phoneAddr} {
		request := httptest.NewRequest(http.MethodGet, framePath, nil)
		request.RemoteAddr = client
		request.Host = "evil.example:8080"
		recorder := httptest.NewRecorder()
		test.view.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusNotFound {
			t.Errorf("GET %s from %s with Host evil.example = %d, want 404", framePath, client, recorder.Code)
		}
	}
	if got := test.obs.connectionCount(); got != 0 {
		t.Errorf("OBS connections = %d, want 0", got)
	}
}

// rawGet sends request as written to server and returns the status code.
func rawGet(t *testing.T, server *httptest.Server, request string) int {
	t.Helper()
	connection, err := net.DialTimeout("tcp", server.Listener.Addr().String(), waitTimeout)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if _, err := io.WriteString(connection, request); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(connection), nil)
	if err != nil {
		t.Fatalf("no answer to %q: %v", request, err)
	}
	defer response.Body.Close()
	return response.StatusCode
}

// On a real server the Host is what net/http says the request is for: the
// Host header, or the host of an absolute-form target, which overrides it.
func TestHostIsCheckedAsTheServerReadsIt(t *testing.T) {
	test := newHarness(t, &fakeOBS{}, "")
	server := httptest.NewServer(test.view)
	defer server.Close()
	cases := []struct {
		name    string
		request string
		want    int
	}{
		{"Host localhost", "GET / HTTP/1.1\r\nHost: localhost:8080\r\nConnection: close\r\n\r\n", http.StatusOK},
		{"Host d2r.local", "GET /frame.jpg HTTP/1.1\r\nHost: d2r.local:8080\r\nConnection: close\r\n\r\n", http.StatusOK},
		{"Host of an outside name", "GET / HTTP/1.1\r\nHost: evil.example:8080\r\nConnection: close\r\n\r\n", http.StatusNotFound},
		{"frame with Host of an outside name", "GET /frame.jpg HTTP/1.1\r\nHost: evil.example\r\nConnection: close\r\n\r\n", http.StatusNotFound},
		{"absolute target of an outside name", "GET http://evil.example:8080/frame.jpg HTTP/1.1\r\nHost: localhost:8080\r\nConnection: close\r\n\r\n", http.StatusNotFound},
		{"no Host at all", "GET / HTTP/1.0\r\n\r\n", http.StatusNotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := rawGet(t, server, c.request); got != c.want {
				t.Errorf("%q = %d, want %d", c.request, got, c.want)
			}
		})
	}
}

// mayServeHost is the widest reading of the rule: true when host's name,
// with the port and one trailing dot aside, is an IP address, localhost or
// ends in .local. A Host it refuses must never be served.
func mayServeHost(host string) bool {
	name := host
	if strings.HasPrefix(name, "[") {
		end := strings.Index(name, "]")
		if end < 0 {
			return false
		}
		if rest := name[end+1:]; rest != "" && !strings.HasPrefix(rest, ":") {
			return false
		}
		name = name[1:end]
	} else if colon := strings.LastIndex(name, ":"); colon >= 0 {
		name = name[:colon]
		if strings.Contains(name, ":") {
			return false
		}
	}
	name = strings.TrimSuffix(name, ".")
	if _, err := netip.ParseAddr(name); err == nil {
		return true
	}
	const suffix = ".local"
	return strings.EqualFold(name, "localhost") ||
		(len(name) >= len(suffix) && strings.EqualFold(name[len(name)-len(suffix):], suffix))
}

func TestMayServeHostAgreesWithTheTables(t *testing.T) {
	for _, host := range servedHosts {
		if !mayServeHost(host) {
			t.Errorf("mayServeHost(%q) = false, want true", host)
		}
	}
	for _, host := range refusedHosts {
		if mayServeHost(host) {
			t.Errorf("mayServeHost(%q) = true, want false", host)
		}
	}
}

// FuzzHost feeds the Host, which any web page can choose (F10). The View
// never panics; it answers the frame or 404, and 404 never contacts OBS.
func FuzzHost(f *testing.F) {
	for _, host := range append(append([]string{}, servedHosts...), refusedHosts...) {
		f.Add(host)
	}
	f.Add("[fe80::1%25eth0]:8080")
	f.Add("localhoſt")
	f.Add("evil.example\x00.local")
	f.Add("[::1]:80:90")
	f.Add("[localhost]:8080")
	f.Fuzz(func(t *testing.T, host string) {
		test := newHarness(t, &fakeOBS{}, "")
		ctx, cancel := context.WithTimeout(context.Background(), waitTimeout)
		defer cancel()
		request := httptest.NewRequest(http.MethodGet, framePath, nil).WithContext(ctx)
		request.RemoteAddr = phoneAddr
		request.Host = host
		recorder := httptest.NewRecorder()
		test.view.ServeHTTP(recorder, request)
		switch recorder.Code {
		case http.StatusOK:
			if !mayServeHost(host) {
				t.Fatalf("Host %q is served, want 404", host)
			}
			expectFrame(t, recorder, "JPEG1")
		case http.StatusNotFound:
			if got := test.obs.connectionCount(); got != 0 {
				t.Fatalf("Host %q: 404 after %d OBS connections, want none", host, got)
			}
		default:
			t.Fatalf("Host %q: frame = %d %q, want 200 or 404", host, recorder.Code, recorder.Body.String())
		}
	})
}
