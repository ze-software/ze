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

// VALIDATES: spec-vrf Phase C (AC-9): BGP sessions referencing or connected
// over VPP cross-connect ports (link-local zone, connected subnet, local IP, or
// BFD interface) are refused under backend vpp, while kernel cross-connects
// and multihop peers over non-XC interfaces remain accepted.
// PREVENTS: BGP peers configured over unshadowed VPP pipe interfaces from
// silently hanging waiting for non-existent Linux TAPs.
func TestValidateBGPVPPCrossConnect(t *testing.T) {
	t.Run("refuses named-instance peer over connected XC subnet under vpp", func(t *testing.T) {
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
		err := validateBGPVPPCrossConnect(tree)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "BGP sessions cannot use cross-connect port xc-a on VPP")
	})

	t.Run("refuses link-local zone naming cross-connect port under vpp", func(t *testing.T) {
		tree := parseBGPTestTree(t, `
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
	})

	t.Run("refuses connection local ip bound to cross-connect port under vpp", func(t *testing.T) {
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
	})

	t.Run("refuses bfd interface naming cross-connect port under vpp", func(t *testing.T) {
		tree := parseBGPTestTree(t, `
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
