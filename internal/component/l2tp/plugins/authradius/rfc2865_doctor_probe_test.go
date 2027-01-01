// Design: docs/features/ai-first.md -- RADIUS server reachability doctor check
// Related: doctor.go -- checkRADIUSServers and udpServerReachable
// Related: rfc2865_nas_obligations_test.go -- capturingRADIUS, and the login requests
// RFC: standards/rfc/short/rfc2865.md -- Access-Request contents (Section 4.1)

package l2tpauthradius

import (
	"bytes"
	"net"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/radius"
)

// TestRFC2865DoctorProbeCarriesAUserPassword runs the doctor check of the
// subscriber servers with its real probe, and reads the request the server
// received. The server answers Access-Reject with no Message-Authenticator, so
// its row accepts such an answer.
//
// VALIDATES: RFC 2865 Section 4.1 on the request `ze doctor` sends to each
// subscriber RADIUS server.
// PREVENTS: a probe with no credential, which a server may drop without an
// answer, so that ze doctor calls a working server unreachable.
//
// RFC requirement: RFC2865-4.1-3 positive -- the Access-Request that the doctor
// check of l2tp auth radius sends to a configured server carries a
// User-Password attribute whose hidden value is that of the password ze-doctor.
// No other credential is looked for.
func TestRFC2865DoctorProbeCarriesAUserPassword(t *testing.T) {
	key := []byte("testing123")
	srv := startCapturingRADIUS(t, key, radius.CodeAccessReject)
	host, port, err := net.SplitHostPort(srv.addr)
	if err != nil {
		t.Fatal(err)
	}
	server := config.NewTree()
	server.Set("address", host)
	server.Set("port", port)
	server.Set("key", string(key))
	server.Set("source-address", "auto")
	server.Set("require-message-authenticator", "false")
	tree := config.NewTree()
	tree.GetOrCreateContainer("l2tp").GetOrCreateContainer("auth").GetOrCreateContainer("radius").
		AddListEntry("server", "primary", server)

	diags := checkRADIUSServers(registry.DoctorCheckContext{Tree: tree})
	probe := decodeCaptured(t, srv)
	if probe.Code != radius.CodeAccessRequest {
		t.Fatalf("the probe has Code %d, want Access-Request", probe.Code)
	}
	if len(probe.FindAttr(radius.AttrUserPassword)) == 0 {
		t.Fatal("the Access-Request of the doctor probe carries no User-Password attribute")
	}
	// An empty password is hidden in 16 octets too, so the value is compared.
	want, err := radius.EncodeUserPassword([]byte("ze-doctor"), key, probe.Authenticator)
	if err != nil {
		t.Fatal(err)
	}
	if got := probe.FindAttr(radius.AttrUserPassword); !bytes.Equal(got, want) {
		t.Fatalf("the User-Password of the doctor probe is % x, want % x, which hides ze-doctor", got, want)
	}
	if len(diags) != 0 {
		t.Fatalf("the server answered the probe, and the doctor reports %+v", diags)
	}
}
