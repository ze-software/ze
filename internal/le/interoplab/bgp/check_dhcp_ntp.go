// Design: docs/architecture/testing/interop.md -- NTP servers from a DHCP lease older than ze's NTP client.
// Related: check_dhcp.go -- waitZeAddress, waitDnsmasq and the other dnsmasq checkers.
// Related: check_rpki_reload.go -- applyZeReload, the SIGHUP reload this checker drives.
package bgp

import (
	"context"
	"errors"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	scenarioDHCPNTPLate = "dhcpv4-ntp-servers-late-dnsmasq"

	// ntpPeersWait covers the start of the NTP plugin and its first query, which
	// waits 4 s for a reply that never comes.
	ntpPeersWait = 60 * time.Second
)

// ntpPeers is the part of `show system ntp peers` the checker reads.
type ntpPeers struct {
	Peers []struct {
		Address string `json:"address"`
	} `json:"peers"`
}

// checkDHCPNTPLate proves that ze's NTP client learns its server from a lease that
// is older than the client. ze binds a one-hour lease with no ntp block. A reload
// then adds a block that names no server. ze must list the server of DHCP option 42,
// and dnsmasq must have acknowledged one request only: a second ACK would be a
// renewal, which names the servers again and proves nothing about the older lease.
func checkDHCPNTPLate(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, scenarioDHCPNTPLate, assertion, cause)
	}
	// Assertion 1. ze holds the lease before it has an NTP client.
	if err := waitZeAddress(ctx, check, dhcpLeasedAddress); err != nil {
		return fail(1, err)
	}
	// Assertion 2. The reload that adds the ntp block is applied.
	if err := applyZeReload(ctx, check.Lab, zeMountedReloadConfig); err != nil {
		return fail(2, err)
	}
	// Assertion 3. The NTP client has the server of the lease, and no other.
	server := labIPv4(check.Network, dnsmasqHostNumber)
	var verdict error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: ntpPeersWait, Interval: dhcpPoll, Description: "ze's NTP servers",
	}, func(probe context.Context) (ntpPeers, error) {
		var answer ntpPeers
		err := queryRPKIReloadJSON(probe, check.Lab, "show system ntp peers", &answer)
		return answer, err
	}, func(answer ntpPeers) bool {
		verdict = ntpPeersVerdict(answer, server)
		return verdict == nil
	})
	if err != nil {
		return fail(3, errors.Join(err, verdict))
	}
	// Assertion 4. No renewal announced the lease again.
	if err := waitDnsmasq(ctx, check.Lab, peerDnsmasq, dhcpPoll, func(log string) (bool, error) {
		return true, dhcpOneLeaseVerdict(log)
	}); err != nil {
		return fail(4, err)
	}
	return nil
}

// ntpPeersVerdict requires server to be ze's only NTP server.
func ntpPeersVerdict(answer ntpPeers, server string) error {
	if len(answer.Peers) != 1 {
		return dhcpCountError("ze lists", len(answer.Peers), "NTP servers, want 1")
	}
	if got := answer.Peers[0].Address; got != server {
		var text textbuf.Buffer
		return errors.New(text.Str("ze's NTP server is ").Str(got).Str(", want ").Str(server).String())
	}
	return nil
}

// dhcpOneLeaseVerdict requires a dnsmasq log that holds one DHCPACK.
func dhcpOneLeaseVerdict(log string) error {
	if acks := dnsmasqEvents(log, dnsmasqAck, ""); acks != 1 {
		return dhcpCountError("dnsmasq acknowledged", acks, "requests, want 1")
	}
	return nil
}
