package fixture

import "testing"

// VALIDATES: the first argument of the session editor driver: a bare port is one of
// 127.0.0.1, and <address>:<port> names a daemon that a client in another network
// namespace reaches.
// PREVENTS: a .ci that names an address and silently drives 127.0.0.1.
// MUTATION: return "127.0.0.1" for each target in sessionEditorTarget, or drop its
// ParseAddrPort error.
func TestSessionEditorTarget(t *testing.T) {
	for _, tc := range []struct {
		target, host, port string
		refused            bool
	}{
		{target: "2222", host: "127.0.0.1", port: "2222"},
		{target: "192.0.2.1:2222", host: "192.0.2.1", port: "2222"},
		{target: "[2001:db8::1]:2222", host: "2001:db8::1", port: "2222"},
		{target: "router:2222", refused: true},
		{target: "192.0.2.1:", refused: true},
		{target: "2001:db8::1", refused: true},
	} {
		host, port, err := sessionEditorTarget(tc.target)
		if tc.refused {
			if err == nil {
				t.Errorf("%q: answered %q port %q, want refused", tc.target, host, port)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", tc.target, err)
			continue
		}
		if host != tc.host {
			t.Errorf("%q: host %q, want %q", tc.target, host, tc.host)
		}
		if port != tc.port {
			t.Errorf("%q: port %q, want %q", tc.target, port, tc.port)
		}
	}
}
