// Design: docs/architecture/dns/as112.md -- The on-box carve-out covers the anycast address
// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: server.go -- answerQuery enforces the compiled policy

package as112

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// as112AlwaysAdmitted are the on-box sources always admitted regardless of
// allow-from and deny-from: loopback (127.0.0.0/8, ::1/128) and the node's
// own four fixed anycast host addresses (/32, /128). The healthcheck probe
// targets a real anycast address or loopback, and the kernel may present
// either as the source of a same-box query depending on routing, so both must
// always be admitted so `request as112 healthcheck` is never blocked.
//
// KNOWN LIMITATION: unlike loopback (never valid as a UDP source over the
// wire), the four anycast addresses are ordinary public, globally-known IPs.
// A remote sender can forge one as its UDP source; this exception cannot
// distinguish that from a genuine local self-query. This does not enable
// exfiltration (the reply goes to the real anycast address, not the spoofed
// sender), but an operator relying on allow-from or deny-from for strict
// access control should be aware that a forged-source query claiming one of
// the node's own anycast addresses bypasses it.
var as112AlwaysAdmitted = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix(anycastV4DirectDelegationHost),
	netip.MustParsePrefix(anycastV4DNAMERedirectionHost),
	netip.MustParsePrefix(anycastV6DirectDelegationHost),
	netip.MustParsePrefix(anycastV6DNAMERedirectionHost),
}

// as112OpenPolicy admits every source, with the on-box exceptions attached.
var as112OpenPolicy = mustBuildAS112OpenPolicy()

func mustBuildAS112OpenPolicy() *sourceaccess.Policy {
	p, err := sourceaccess.Build("service as112", nil, nil, policygroup.Lookup{}, as112AlwaysAdmitted...)
	if err != nil {
		panic("BUG: as112: open access policy: " + err.Error())
	}
	return p
}

// as112Access holds the compiled source access policy and the configured
// member counts for `show as112`, counting each group reference once
// regardless of its size. Only the immutable policy reaches the query path.
type as112Access struct {
	policy     *sourceaccess.Policy
	allowCount int
	denyCount  int
}

func defaultAS112Access() as112Access {
	return as112Access{policy: as112OpenPolicy}
}

func buildAS112Access(block map[string]any, groups policygroup.Lookup) (as112Access, error) {
	allow := sourceaccess.Members(block, "allow-from")
	deny := sourceaccess.Members(block, "deny-from")
	p, err := sourceaccess.Build("service as112", allow, deny, groups, as112AlwaysAdmitted...)
	if err != nil {
		return as112Access{}, err
	}
	return as112Access{policy: p, allowCount: len(allow), denyCount: len(deny)}, nil
}
