package rpc

import "testing"

// VALIDATES: a check stays silent only for a route its protocol cannot own.
// PREVENTS: an unknown owner read as "not mine", which drops the warning that keeps a
// remote operator connected.
func TestSessionRouteForJudgesUnknownOwner(t *testing.T) {
	route := func(protocol string) *SessionRoute {
		return &SessionRoute{RouteProtocol: protocol, RoutePrefix: "203.0.113.0/24"}
	}
	for _, test := range []struct {
		name   string
		origin *VerifyOrigin
		judged bool
		prefix string
	}{
		{"no origin", nil, false, ""},
		{"local commit", &VerifyOrigin{LocalVerified: true, SessionRoute: route("static")}, false, ""},
		{"own route", &VerifyOrigin{SessionRoute: route("static")}, true, "203.0.113.0/24"},
		{"another protocol", &VerifyOrigin{SessionRoute: route("ospf")}, false, ""},
		{"unknown owner", &VerifyOrigin{SessionRoute: route("")}, true, "203.0.113.0/24"},
		{"no route for a remote session", &VerifyOrigin{RemoteAddr: "203.0.113.9"}, true, ""},
		{"neither a route nor an address", &VerifyOrigin{}, false, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, judged := test.origin.SessionRouteFor("static")
			if judged != test.judged {
				t.Fatalf("judged = %v, want %v", judged, test.judged)
			}
			if got.RoutePrefix != test.prefix {
				t.Fatalf("prefix = %q, want %q", got.RoutePrefix, test.prefix)
			}
		})
	}
}
