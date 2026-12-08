// Design: docs/architecture/appliance/docker-host.md -- executable aliases for kernel fixtures.

package dockerhost

import "testing"

// TestFunctionalToolsOverrideTheBusyboxAliases checks the guest's actual
// executable links. Kernel fixtures need full iproute2 and nftables, and the
// namespace harness needs libcap's tools before it starts the fixtures.
func TestFunctionalToolsOverrideTheBusyboxAliases(t *testing.T) {
	for link, name := range map[string]string{
		"/sbin/ip":         "ip",
		"/usr/sbin/nft":    "nft",
		"/usr/sbin/setcap": "setcap",
		"/usr/sbin/getcap": "getcap",
	} {
		want := shippedDir + "/" + name
		if got := shippedLinks[link]; got != want {
			t.Errorf("%s links to %q, want the shipped tool %q", link, got, want)
		}
	}
}

// TestFunctionalTestToolsAreOnThePath checks the links a functional test
// reaches its tools by. A test's helper starts as `python3` or through
// `#!/usr/bin/env python3`, an isolated plugin through
// `#!/usr/bin/env -S python3 -I`, which busybox's env refuses, and the ExaBGP
// peer as `exabgp`.
//
// VALIDATES: the guest's PATH answers python3 and exabgp from the image's own
// Python tree, and /usr/bin/env is GNU env and not the busybox applet.
// PREVENTS: a python3 or ExaBGP test failing in the guest before it tests
// anything, for a tool the image carries and nothing links.
func TestFunctionalTestToolsAreOnThePath(t *testing.T) {
	for link, want := range map[string]string{
		"/usr/bin/env":     shippedDir + "/env",
		"/usr/bin/python3": shippedDir + "/python/bin/python3",
		"/usr/bin/exabgp":  shippedDir + "/python/bin/exabgp",
	} {
		if got := shippedLinks[link]; got != want {
			t.Errorf("%s links to %q, want the shipped tool %q", link, got, want)
		}
	}
}
