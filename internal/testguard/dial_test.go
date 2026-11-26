package testguard

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDialGuard_Allows(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	tmp := filepath.Join(root, "tmp")
	// elsewhere stands for a socket outside the temporary folder; link is a
	// link to it from inside, and linkDir one to its folder.
	elsewhere := filepath.Join(root, "elsewhere", "agent.sock")
	link := filepath.Join(tmp, "link.sock")
	linkDir := filepath.Join(tmp, "state")
	for _, dir := range []string{tmp, filepath.Dir(elsewhere)} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(elsewhere, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for path, target := range map[string]string{link: elsewhere, linkDir: filepath.Dir(elsewhere)} {
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	}
	guard := newDialGuard(tmp)
	tests := []struct {
		name    string
		network string
		addr    string
		want    bool
	}{
		{name: "loopback", network: "tcp", addr: "127.0.0.1:8080", want: true},
		{name: "loopback's range", network: "tcp", addr: "127.8.9.10:80", want: true},
		{name: "loopback over tcp4", network: "tcp4", addr: "127.0.0.1:0", want: true},
		{name: "ipv6 loopback", network: "tcp", addr: "[::1]:443", want: true},
		{name: "ipv6 loopback with a zone", network: "tcp6", addr: "[::1%lo0]:443", want: true},
		{name: "localhost", network: "tcp", addr: "localhost:8080", want: true},
		{name: "localhost in another case", network: "tcp", addr: "LocalHost:8080", want: true},
		{name: "a socket in the temporary folder", network: "unix", addr: filepath.Join(tmp, "t", "agent.sock"), want: true},
		{name: "a datagram socket in the temporary folder", network: "unixgram", addr: filepath.Join(tmp, "log.sock"), want: true},
		{name: "an address off the Mac", network: "tcp", addr: "192.0.2.1:443", want: false},
		{name: "a host name", network: "tcp", addr: "api.appstoreconnect.apple.com:443", want: false},
		{name: "a name starting localhost", network: "tcp", addr: "localhost.example.com:80", want: false},
		{name: "an ipv6 address off the Mac", network: "tcp", addr: "[2001:db8::1]:443", want: false},
		{name: "every address", network: "tcp", addr: "0.0.0.0:80", want: false},
		{name: "udp off the Mac", network: "udp", addr: "192.0.2.1:53", want: false},
		{name: "no port", network: "tcp", addr: "127.0.0.1", want: false},
		{name: "a socket in a home", network: "unix", addr: "/Users/someone/.gnupg/S.gpg-agent", want: false},
		{name: "a socket outside the temporary folder", network: "unix", addr: elsewhere, want: false},
		{name: "a link leading outside", network: "unix", addr: link, want: false},
		{name: "a socket in a linked folder leading outside", network: "unix", addr: filepath.Join(linkDir, "agent.sock"), want: false},
		{name: "a climb out through a link", network: "unix", addr: linkDir + "/../missing.sock", want: false},
		{name: "a climb out", network: "unix", addr: tmp + "/../elsewhere/agent.sock", want: false},
		{name: "a folder sharing the temporary folder's prefix", network: "unix", addr: tmp + "x/agent.sock", want: false},
		{name: "a relative socket", network: "unixpacket", addr: "agent.sock", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := guard.allows(tt.network, tt.addr); got != tt.want {
				t.Errorf("allows(%q, %q) = %v, want %v", tt.network, tt.addr, got, tt.want)
			}
		})
	}
}

func TestDialGuard_BlocksDialsOffTheMac(t *testing.T) {
	t.Parallel()
	var dialled []string
	tmp := t.TempDir()
	guard := newDialGuard(tmp)
	dial := guard.wrap(func(_ context.Context, _, addr string) (net.Conn, error) {
		dialled = append(dialled, addr)
		return nil, errors.New("a stand-in never connects")
	})

	_, err := dial(t.Context(), "tcp", "192.0.2.1:443")
	if want := "testguard: blocked dial to 192.0.2.1:443"; err == nil || err.Error() != want {
		t.Errorf("dial to 192.0.2.1:443: error = %v, want %q", err, want)
	}
	_, _ = dial(t.Context(), "tcp", "api.appstoreconnect.apple.com:443")
	_, _ = dial(t.Context(), "tcp", "192.0.2.1:443")
	_, _ = dial(t.Context(), "tcp", "127.0.0.1:8080")
	_, _ = dial(t.Context(), "unix", "/nonexistent/agent.sock")
	_, _ = dial(t.Context(), "unix", filepath.Join(tmp, "agent.sock"))

	if want := []string{"127.0.0.1:8080", filepath.Join(tmp, "agent.sock")}; !slices.Equal(dialled, want) {
		t.Errorf("dials passed on = %q, want %q alone", dialled, want)
	}
	want := []string{
		"blocked dial to /nonexistent/agent.sock",
		"blocked dial to 192.0.2.1:443 (2 times)",
		"blocked dial to api.appstoreconnect.apple.com:443",
	}
	if got := guard.escapes(); !slices.Equal(got, want) {
		t.Errorf("escapes() = %q, want %q", got, want)
	}
}

func TestDialGuard_HoldsForTransportsClonedAfter(t *testing.T) {
	t.Parallel()
	var listen net.ListenConfig
	ln, err := listen.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	tmp, err := os.MkdirTemp("", "tg") //nolint:usetesting // t.TempDir's path, holding the test's name, can pass the 104 bytes macOS allows a unix socket's
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tmp) })
	socket, err := listen.Listen(t.Context(), "unix", filepath.Join(tmp, "agent.sock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = socket.Close() })
	guard := newDialGuard(tmp)
	transport := &http.Transport{}
	if err := guard.install(transport); err != nil {
		t.Fatalf("install() error = %v", err)
	}

	for name, tr := range map[string]*http.Transport{"the transport": transport, "its clone": transport.Clone()} {
		for _, blocked := range [][2]string{{"tcp", "192.0.2.1:443"}, {"unix", "/nonexistent/agent.sock"}} {
			if _, err := tr.DialContext(t.Context(), blocked[0], blocked[1]); err == nil || !strings.Contains(err.Error(), "blocked dial") {
				t.Errorf("%s dialled %s %s: error = %v, want it blocked", name, blocked[0], blocked[1], err)
			}
		}
		for _, allowed := range []net.Addr{ln.Addr(), socket.Addr()} {
			conn, err := tr.DialContext(t.Context(), allowed.Network(), allowed.String())
			if err != nil {
				t.Errorf("%s dialled %s %s: error = %v, want a connection", name, allowed.Network(), allowed, err)
				continue
			}
			_ = conn.Close()
		}
	}
}

func TestDialGuard_NeedsAnHTTPTransport(t *testing.T) {
	t.Parallel()
	if err := newDialGuard(t.TempDir()).install(roundTripper(nil)); err == nil {
		t.Error("install() of a RoundTripper that isn't an *http.Transport: no error, want one")
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}
