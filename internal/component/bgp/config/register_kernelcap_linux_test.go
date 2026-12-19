// Design: docs/architecture/doctor-and-health-checks.md -- kernel capabilities
// Related: register_kernelcap_linux.go -- BGP TCP MD5 enrollment

//go:build linux

package bgpconfig

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/kernelcap"
)

// VALIDATES: startup refuses a missing TCP_MD5SIG only for a peer or dynamic
// template with an effective key.
// PREVENTS: an unused group default blocking unrelated sessions.
func TestBGPTCPMD5KernelCapability(t *testing.T) {
	t.Cleanup(kernelcap.ForceAnswersForTest("bgp-tcp-md5=absent"))
	for _, tc := range []struct {
		name   string
		config string
		refuse bool
	}{
		{"direct", `bgp { peer p { connection { md5 { password sample; } } } }`, true},
		{"group member", `bgp { group g {
			peer p { connection { md5 { password sample; } } }
		} }`, true},
		{"inherited", `bgp { group g {
			connection { md5 { password sample; } }
			peer p { connection { remote { ip 192.0.2.1; } } }
		} }`, true},
		{"dynamic template", `bgp { group g {
			connection {
				remote { ip dynamic; connect false; range 192.0.2.0/24; }
				md5 { password sample; }
			}
		} }`, true},
		{"unused default", `bgp { group g { connection { md5 { password sample; } } } }`, false},
		{"empty override", `bgp { group g {
			connection { md5 { password sample; } }
			peer p { connection { md5 { password ""; } } }
		} }`, false},
		{"inactive", `bgp { inactive: peer p { connection { md5 { password sample; } } } }`, false},
		{"ordinary peer", peerConfigWithTwoPeers, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := parsedTree(t, tc.config)
			err := kernelcap.RefuseForStart(tree, nil)
			if tc.refuse {
				require.ErrorContains(t, err, "CONFIG_TCP_MD5SIG")
				return
			}
			require.NoError(t, err)
		})
	}
}
