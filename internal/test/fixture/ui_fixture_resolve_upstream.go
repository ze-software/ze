// Design: docs/functional-tests.md -- the in-process DNS stub of a fixture that runs `| resolve`
// Related: internal/test/mock/dns/server.go -- the stub this file starts
// Related: ui_fixture_show_bgp_declared_shapes.go -- a fixture that uses it
// Related: ui_fixture_show_bgp_plugin_shapes.go -- a fixture that uses it

package fixture

import (
	"fmt"
	"strings"

	mdns "github.com/miekg/dns"

	dnsmock "github.com/ze-software/ze/internal/test/mock/dns"
)

// envSystemNameServer is the variable that gives a daemon its DNS servers. It
// takes a port, which the `system name-server` leaf does not, so a fixture
// needs no right to bind port 53.
const envSystemNameServer = "ze.system.name-server"

// resolveUpstream is the DNS server a fixture's daemon asks for `| resolve`.
// It answers NXDOMAIN for every PTR question, so the name a row gains is empty,
// and the query log is what proves that the daemon asked. The caller MUST call
// close.
type resolveUpstream struct {
	server  *dnsmock.Server
	queries synchronizedBuffer
}

func startResolveUpstream() (*resolveUpstream, error) {
	server, err := dnsmock.Start("127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	upstream := &resolveUpstream{server: server}
	server.LogQueries(&upstream.queries)
	return upstream, nil
}

func (u *resolveUpstream) close() {
	_ = u.server.Close() //nolint:errcheck // fixture cleanup: the process ends next
}

// nameServer is the envSystemNameServer value that points a daemon at the stub.
func (u *resolveUpstream) nameServer() string {
	return u.server.Addr().String() + " source-address auto"
}

// checkAsked reports the first address whose PTR question never arrived.
func (u *resolveUpstream) checkAsked(addresses ...string) error {
	asked := u.queries.String()
	for _, address := range addresses {
		name, err := mdns.ReverseAddr(address)
		if err != nil {
			return fmt.Errorf("reverse name of %q: %w", address, err)
		}
		if !strings.Contains(asked, "query "+name+" PTR\n") {
			return fmt.Errorf("`| resolve` never asked the DNS server for %s; it asked:\n%s", address, asked)
		}
	}
	return nil
}
