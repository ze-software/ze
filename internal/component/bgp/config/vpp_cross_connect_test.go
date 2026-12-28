// Design: docs/architecture/config/syntax.md -- tests for BGP refusal over VPP cross-connect ports

package bgpconfig

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

func parseBGPTestTree(t *testing.T, input string) *config.Tree {
	t.Helper()
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewParser(schema).Parse(input)
	require.NoError(t, err)
	return tree
}

// VALIDATES: spec-vrf-vpp-advanced Phase 5 (AC-4): BGP sessions over VPP
// cross-connect ports (and per-VLAN cross-connect units) are admitted when
// VPP LCP host mirroring is active (vpp.lcp.enabled true/default, empty
// vpp.lcp.netns, and port not enslaved to a bridge), while non-LCP
// configurations (vpp.lcp.enabled false, vpp.lcp.netns set, or bridged
// cross-connect ports) remain refused across connected IP, link-local zone,
// local IP, and BFD interface references.
// PREVENTS: spurious refusal of LCP-mirrored VPP cross-connect BGP peers, or
// silently accepting BGP peers over un-mirrored / bridged cross-connect ports.
func TestValidateBGPVPPCrossConnect(t *testing.T) {
	t.Run("admits named-instance peer over connected XC subnet under vpp with host LCP", func(t *testing.T) {
		tree := parseBGPTestTree(t, `
interface {
  backend vpp;
  cross-connect xc0 {
    port {
      xc-a { unit 0 { ipv4 { address [ 192.0.2.1/30 ]; } } }
      xc-b { unit 0 { ipv4 { address [ 192.0.2.2/30 ]; } } }
    }
  }
}
network {
  instance red {
    table 1001;
    interface [ xc-a ];
    bgp {
      router-id 192.0.2.1;
      peer to-blue {
        session { asn { remote 65002; } }
        connection { remote { ip 192.0.2.2; } }
      }
    }
  }
}
`)
		assert.NoError(t, validateBGPVPPCrossConnect(tree))
	})

	t.Run("admits named-instance peer over cross-connect VLAN unit with host LCP", func(t *testing.T) {
		tree := parseBGPTestTree(t, `
interface {
  backend vpp;
  cross-connect xc0 {
    port {
      xc-a { unit 10 { vlan-id 10; ipv4 { address [ 192.0.2.1/30 ]; } } }
      xc-b { unit 10 { vlan-id 10; ipv4 { address [ 192.0.2.2/30 ]; } } }
    }
  }
}
network {
  instance red {
    table 1001;
    interface [ xc-a.10 ];
    bgp {
      router-id 192.0.2.1;
      peer to-blue {
        session { asn { remote 65002; } }
        connection { remote { ip 192.0.2.2; } }
      }
    }
  }
}
`)
		assert.NoError(t, validateBGPVPPCrossConnect(tree))
	})

	t.Run("admits link-local zone, local ip, and bfd interface on XC port with host LCP", func(t *testing.T) {
		tree := parseBGPTestTree(t, `
interface {
  backend vpp;
  cross-connect xc0 {
    port {
      xc-a { unit 0 { ipv4 { address [ 192.0.2.1/30 ]; } } }
      xc-b { unit 0 { ipv4 { address [ 192.0.2.2/30 ]; } } }
    }
  }
}
network {
  instance red {
    table 1001;
    interface [ xc-a ];
    bgp {
      router-id 1.1.1.1;
      peer p-ll {
        session { asn { remote 65002; } }
        connection { remote { ip fe80::2%xc-a; } }
      }
      peer p-local {
        session { asn { remote 65002; } }
        connection {
          local { ip 192.0.2.1; }
          remote { ip 198.51.100.2; }
          bfd { interface xc-a; }
        }
      }
    }
  }
}
`)
		assert.NoError(t, validateBGPVPPCrossConnect(tree))
	})

	t.Run("refuses named-instance peer over connected XC subnet when vpp lcp enabled false", func(t *testing.T) {
		tree := parseBGPTestTree(t, `
vpp {
  lcp { enabled false; }
}
interface {
  backend vpp;
  cross-connect xc0 {
    port {
      xc-a { unit 0 { ipv4 { address [ 192.0.2.1/30 ]; } } }
      xc-b { unit 0 { ipv4 { address [ 192.0.2.2/30 ]; } } }
    }
  }
}
network {
  instance red {
    table 1001;
    interface [ xc-a ];
    bgp {
      router-id 192.0.2.1;
      peer to-blue {
        session { asn { remote 65002; } }
        connection { remote { ip 192.0.2.2; } }
      }
    }
  }
}
`)
		err := validateBGPVPPCrossConnect(tree)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "BGP sessions cannot use cross-connect port xc-a on VPP")
		assert.Contains(t, err.Error(), "set vpp lcp enabled true")
	})

	t.Run("refuses link-local zone naming cross-connect port when vpp lcp netns is set", func(t *testing.T) {
		tree := parseBGPTestTree(t, `
vpp {
  lcp { enabled true; netns dataplane; }
}
interface {
  backend vpp;
  cross-connect xc0 {
    port {
      xc-a {}
      xc-b {}
    }
  }
}
bgp {
  peer p1 {
    session { asn { remote 65002; } }
    connection { remote { ip fe80::2%xc-a; } }
  }
}
`)
		err := validateBGPVPPCrossConnect(tree)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "connection remote ip")
		assert.Contains(t, err.Error(), "xc-a")
		assert.Contains(t, err.Error(), "delete vpp lcp netns")
	})

	t.Run("refuses connection local ip bound to bridged cross-connect port under vpp", func(t *testing.T) {
		tree := parseBGPTestTree(t, `
interface {
  backend vpp;
  cross-connect xc0 {
    port {
      xc-a { unit 0 { ipv4 { address [ 192.0.2.1/30 ]; } } }
      xc-b { unit 0 { ipv4 { address [ 192.0.2.2/30 ]; } } }
    }
  }
  bridge br0 {
    member [ xc-a ];
  }
}
network {
  instance red {
    table 1001;
    interface [ xc-a ];
    bgp {
      router-id 1.1.1.1;
      peer p1 {
        session { asn { remote 65002; } }
        connection {
          local { ip 192.0.2.1; }
          remote { ip 198.51.100.2; }
        }
      }
    }
  }
}
`)
		err := validateBGPVPPCrossConnect(tree)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "connection local ip")
		assert.Contains(t, err.Error(), "bridge")
	})

	t.Run("refuses bfd interface naming cross-connect port when vpp lcp enabled false", func(t *testing.T) {
		tree := parseBGPTestTree(t, `
vpp {
  lcp { enabled false; }
}
interface {
  backend vpp;
  cross-connect xc0 {
    port {
      xc-a {}
      xc-b {}
    }
  }
}
bgp {
  peer p1 {
    session { asn { remote 65002; } }
    connection {
      remote { ip 198.51.100.2; }
      bfd { interface xc-a; }
    }
  }
}
`)
		err := validateBGPVPPCrossConnect(tree)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "connection bfd interface")
	})

	t.Run("allows same config under kernel backend", func(t *testing.T) {
		tree := parseBGPTestTree(t, `
interface {
  backend kernel;
  cross-connect xc0 {
    port {
      xc-a { unit 0 { ipv4 { address [ 192.0.2.1/30 ]; } } }
      xc-b { unit 0 { ipv4 { address [ 192.0.2.2/30 ]; } } }
    }
  }
}
network {
  instance red {
    table 1001;
    interface [ xc-a ];
    bgp {
      router-id 192.0.2.1;
      peer to-blue {
        session { asn { remote 65002; } }
        connection { remote { ip 192.0.2.2; } }
      }
    }
  }
}
`)
		assert.NoError(t, validateBGPVPPCrossConnect(tree))
	})
}
