// Design: docs/features/interfaces.md -- NTP client outbound source-address tests
// Related: query.go -- queryServerFrom, queryWithinFrom
// Related: ntp.go -- parseNTPConfig, syncWorker.doSync

package ntp

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/beevik/ntp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestNTPQuerySource verifies A-4 and AC-4/AC-28: queryServerFrom binds the
// configured source address on the UDP socket and refuses unstated, listener,
// and mismatched sources without sending any packet.
//
// VALIDATES: A-4 -- queryServerFrom binds 127.0.0.2 on the NTP UDP socket and
// refuses SourceUnstated, SourceListener, and wrong-family sources.
// PREVENTS: NTP queries leaving from an OS-chosen address instead of the
// configured source-address.
func TestNTPQuerySource(t *testing.T) {
	var lc net.ListenConfig
	pc, err := lc.ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = pc.Close() })

	seenHost := make(chan string, 1)
	go func() {
		buf := make([]byte, sntpPacketLen)
		for {
			n, raddr, readErr := pc.ReadFrom(buf)
			if readErr != nil {
				return
			}
			if n < sntpPacketLen {
				continue
			}
			host, _, _ := net.SplitHostPort(raddr.String())
			select {
			case seenHost <- host:
			default:
			}
			reply := make([]byte, sntpPacketLen)
			// LI=0, VN=4, Mode=4 (server), Stratum=2.
			reply[0] = (4 << 3) | 4
			reply[1] = 2
			// Echo transmit timestamp (bytes 40..47) into origin timestamp (bytes 24..31).
			copy(reply[24:32], buf[40:48])
			// Populate receive/transmit timestamps near current NTP epoch time.
			const ntpEpochOffset = 2208988800
			nowSec := uint32(time.Now().Unix() + ntpEpochOffset)
			binary.BigEndian.PutUint32(reply[16:20], nowSec-1)
			binary.BigEndian.PutUint32(reply[32:36], nowSec)
			binary.BigEndian.PutUint32(reply[40:44], nowSec)
			_, _ = pc.WriteTo(reply, raddr)
		}
	}()

	_, err = queryServerFrom(pc.LocalAddr().String(), network.SourceAddress{})
	require.ErrorIs(t, err, network.ErrUnstatedSource)

	_, err = queryServerFrom(pc.LocalAddr().String(), network.SourceAddressListener())
	require.ErrorIs(t, err, network.ErrListenerSourceUnresolved)

	v6Src, err := network.SourceAddressFromAddr(netip.MustParseAddr("::1"))
	require.NoError(t, err)
	_, err = queryServerFrom(pc.LocalAddr().String(), v6Src)
	require.ErrorIs(t, err, network.ErrSourceFamilyMismatch)

	src, err := network.SourceAddressFromAddr(netip.MustParseAddr("127.0.0.2"))
	require.NoError(t, err)
	resp, err := queryServerFrom(pc.LocalAddr().String(), src)
	require.NoError(t, err)
	assert.Equal(t, uint8(2), resp.Stratum)

	select {
	case h := <-seenHost:
		assert.Equal(t, "127.0.0.2", h)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for NTP query packet")
	}
}

// TestNTPUnusableServerHoldsOffDHCP verifies AC-24: when configured NTP server
// entries exist and zero have a usable source-address, doSync queries neither
// the configured server nor a DHCP-offered server, while verifyNTPConfig
// refuses the configuration.
//
// VALIDATES: AC-24 -- missing/unspecified source-address keeps configured
// entries in Servers so DHCP-offered servers are not queried at start, and
// verifyNTPConfig refuses the config at validate/commit/reload.
// PREVENTS: Ze silently falling back to DHCP-offered NTP servers when all
// configured servers lack a usable source-address.
func TestNTPUnusableServerHoldsOffDHCP(t *testing.T) {
	restoreNTPSeams(t)
	var queried []string
	ntpQueryFn = func(addr string) (*ntp.Response, error) {
		queried = append(queried, addr)
		return nil, errTestUnreachable
	}
	ntpQueryFromFn = func(addr string, _ network.SourceAddress) (*ntp.Response, error) {
		queried = append(queried, addr)
		return nil, errTestUnreachable
	}

	raw := `{"environment":{"ntp":{"enabled":"true","server":{"time1":{"address":"192.0.2.123"}}}}}`
	cfg, err := parseNTPConfig(raw)
	require.NoError(t, err)
	require.Equal(t, []string{"192.0.2.123"}, cfg.Servers)
	require.Contains(t, cfg.ServerErrs, "192.0.2.123")

	err = verifyNTPConfig([]sdk.ConfigSection{{Root: configRootEnvironment, Data: raw}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "set environment ntp server time1 source-address auto")

	w := newSyncWorker(cfg, nil)
	w.session.learned.record(leaseUnit{name: "eth0", unit: "0"}, []string{"192.0.2.200"}, true)
	synced := w.doSync(slogutil.DiscardLogger())
	assert.False(t, synced)
	assert.Empty(t, queried, "neither configured nor DHCP-offered server may be queried")
}

// TestNTPQueryAndDoctorUseSharedLookup verifies AC-2 and AC-24: queryWithinFrom
// and probeNTPServer resolve hostnames exclusively via network.DialUDPContext,
// refuse without a DNS client, and reach the address returned by Ze's DNS
// client.
//
// VALIDATES: spec-names-never-through-resolv-conf AC-2, AC-24.
// PREVENTS: NTP queries or doctor probes falling back to net.Dialer / /etc/resolv.conf.
func TestNTPQueryAndDoctorUseSharedLookup(t *testing.T) {
	restoreEmpty := network.RegisterDNSClient(nil)
	t.Cleanup(restoreEmpty)

	_, err := queryWithinFrom("ntp.example.invalid:123", network.SourceAddressAuto(), 200*time.Millisecond)
	require.Error(t, err)
	err = probeNTPServer("ntp.example.invalid:123", network.SourceAddressAuto(), 200*time.Millisecond)
	require.Error(t, err)

	var lc net.ListenConfig
	pc, err := lc.ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = pc.Close() })
	_, port, err := net.SplitHostPort(pc.LocalAddr().String())
	require.NoError(t, err)

	go func() {
		buf := make([]byte, sntpPacketLen)
		for {
			n, raddr, readErr := pc.ReadFrom(buf)
			if readErr != nil {
				return
			}
			if n < sntpPacketLen {
				continue
			}
			reply := make([]byte, sntpPacketLen)
			reply[0] = (4 << 3) | 4
			reply[1] = 2
			copy(reply[24:32], buf[40:48])
			const ntpEpochOffset = 2208988800
			nowSec := uint32(time.Now().Unix() + ntpEpochOffset)
			binary.BigEndian.PutUint32(reply[16:20], nowSec-1)
			binary.BigEndian.PutUint32(reply[32:36], nowSec)
			binary.BigEndian.PutUint32(reply[40:44], nowSec)
			_, _ = pc.WriteTo(reply, raddr)
		}
	}()

	restoreDNS := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		if name == "ntp.example.test" && qtype == network.DNSTypeA {
			return []string{"127.0.0.1"}, 60, "NOERROR", nil
		}
		return nil, 0, "NOERROR", nil
	}))
	t.Cleanup(restoreDNS)

	target := net.JoinHostPort("ntp.example.test", port)
	resp, err := queryWithinFrom(target, network.SourceAddressAuto(), time.Second)
	require.NoError(t, err)
	assert.Equal(t, uint8(2), resp.Stratum)

	require.NoError(t, probeNTPServer(target, network.SourceAddressAuto(), time.Second))
}
