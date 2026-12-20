package format

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestNegotiatedToDecodedFQDN(t *testing.T) {
	t.Parallel()
	id := capability.PeerIdentity{LocalASN: 65001, PeerASN: 65002}

	t.Run("both_hostname_and_domain", func(t *testing.T) {
		t.Parallel()
		neg := capability.Negotiate(nil, []capability.Capability{
			&capability.FQDN{Hostname: "edge01", DomainName: "example.net"},
		}, id)
		decoded := NegotiatedToDecoded(neg)
		require.NotNil(t, decoded.FQDN)
		assert.Equal(t, "edge01", decoded.FQDN.Hostname)
		assert.Equal(t, "example.net", decoded.FQDN.DomainName)
	})

	t.Run("hostname_only", func(t *testing.T) {
		t.Parallel()
		neg := capability.Negotiate(nil, []capability.Capability{
			&capability.FQDN{Hostname: "edge01"},
		}, id)
		decoded := NegotiatedToDecoded(neg)
		require.NotNil(t, decoded.FQDN)
		assert.Equal(t, "edge01", decoded.FQDN.Hostname)
		assert.Empty(t, decoded.FQDN.DomainName)
	})

	t.Run("absent", func(t *testing.T) {
		t.Parallel()
		neg := capability.Negotiate(nil, nil, id)
		decoded := NegotiatedToDecoded(neg)
		assert.Nil(t, decoded.FQDN)
	})
}

// negotiatedObject decodes the JSON event out and returns its bgp.negotiated object, failing
// the test when the event does not parse or either level is not an object.
func negotiatedObject(t *testing.T, out string) map[string]any {
	t.Helper()
	var doc map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &doc))
	bgp, ok := doc["bgp"].(map[string]any)
	require.True(t, ok, "event JSON should contain a bgp object: %s", out)
	neg, ok := bgp["negotiated"].(map[string]any)
	require.True(t, ok, "bgp should contain a negotiated object: %s", out)
	return neg
}

func TestJSONEncoderNegotiatedFQDN(t *testing.T) {
	t.Parallel()
	enc := NewJSONEncoder("1.0")
	peer := &plugin.PeerInfo{
		Address:      netip.MustParseAddr("192.0.2.1"),
		LocalAddress: netip.MustParseAddr("192.0.2.2"),
		LocalAS:      65001,
		PeerAS:       rpc.RemoteASOf(65002),
	}

	t.Run("with_both", func(t *testing.T) {
		t.Parallel()
		out := enc.Negotiated(peer, DecodedNegotiated{
			MessageSize:  4096,
			HoldTime:     90,
			RouteRefresh: "absent",
			Families:     []string{"ipv4/unicast"},
			FQDN:         &DecodedFQDN{Hostname: "edge01", DomainName: "example.net"},
		})
		neg := negotiatedObject(t, out)
		fqdn, ok := neg["fqdn"].(map[string]any)
		require.True(t, ok, "negotiated JSON should contain fqdn: %s", out)
		assert.Equal(t, "edge01", fqdn["hostname"])
		assert.Equal(t, "example.net", fqdn["domain"])
	})

	t.Run("hostname_only_omits_domain", func(t *testing.T) {
		t.Parallel()
		out := enc.Negotiated(peer, DecodedNegotiated{
			MessageSize:  4096,
			HoldTime:     90,
			RouteRefresh: "absent",
			Families:     []string{"ipv4/unicast"},
			FQDN:         &DecodedFQDN{Hostname: "edge01"},
		})
		neg := negotiatedObject(t, out)
		fqdn, ok := neg["fqdn"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "edge01", fqdn["hostname"])
		_, hasDomain := fqdn["domain"]
		assert.False(t, hasDomain, "empty domain should be omitted")
	})

	t.Run("domain_only_omits_hostname", func(t *testing.T) {
		t.Parallel()
		out := enc.Negotiated(peer, DecodedNegotiated{
			MessageSize:  4096,
			HoldTime:     90,
			RouteRefresh: "absent",
			Families:     []string{"ipv4/unicast"},
			FQDN:         &DecodedFQDN{DomainName: "example.net"},
		})
		neg := negotiatedObject(t, out)
		fqdn, ok := neg["fqdn"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "example.net", fqdn["domain"])
		_, hasHost := fqdn["hostname"]
		assert.False(t, hasHost, "empty hostname should be omitted")
	})

	t.Run("empty_fqdn_struct_omits_fqdn", func(t *testing.T) {
		t.Parallel()
		out := enc.Negotiated(peer, DecodedNegotiated{
			MessageSize:  4096,
			HoldTime:     90,
			RouteRefresh: "absent",
			Families:     []string{"ipv4/unicast"},
			FQDN:         &DecodedFQDN{},
		})
		neg := negotiatedObject(t, out)
		_, hasFQDN := neg["fqdn"]
		assert.False(t, hasFQDN, "empty FQDN struct must not emit an empty object: %s", out)
	})

	t.Run("absent_omits_fqdn", func(t *testing.T) {
		t.Parallel()
		out := enc.Negotiated(peer, DecodedNegotiated{
			MessageSize:  4096,
			HoldTime:     90,
			RouteRefresh: "absent",
			Families:     []string{"ipv4/unicast"},
		})
		neg := negotiatedObject(t, out)
		_, hasFQDN := neg["fqdn"]
		assert.False(t, hasFQDN, "absent fqdn must not emit an empty key: %s", out)
	})
}
