package bgp

import (
	"encoding/json"
	"testing"
)

// VALIDATES: the verdict accepts the one server of the lease only.
// PREVENTS: an empty list, another server or a server beside it passing the scenario.
func TestNTPPeersVerdict(t *testing.T) {
	const server = "172.30.0.20"
	for _, tc := range []struct {
		answer string
		ok     bool
	}{
		{`{"peers":[{"address":"172.30.0.20","reach":0}],"peer-count":1}`, true},
		{`{"peers":[],"peer-count":0}`, false},
		{`{}`, false},
		{`{"peers":[{"address":"172.30.0.21"}],"peer-count":1}`, false},
		{`{"peers":[{"address":"172.30.0.20"},{"address":"172.30.0.21"}],"peer-count":2}`, false},
	} {
		var answer ntpPeers
		if err := json.Unmarshal([]byte(tc.answer), &answer); err != nil {
			t.Fatal(err)
		}
		if err := ntpPeersVerdict(answer, server); (err == nil) != tc.ok {
			t.Errorf("%s: verdict %v, want ok %v", tc.answer, err, tc.ok)
		}
	}
}

// VALIDATES: one ACK is one announcement of the lease.
// PREVENTS: a renewal hiding a client that never learned the older lease.
func TestDHCPOneLeaseVerdict(t *testing.T) {
	ack := "DHCPACK(eth0) 172.30.0.50 " + zeMAC
	for _, tc := range []struct {
		log string
		ok  bool
	}{
		{dnsmasqLog("DHCPDISCOVER(eth0) "+zeMAC, ack), true},
		{dnsmasqLog("DHCPDISCOVER(eth0) " + zeMAC), false},
		{dnsmasqLog(ack, ack), false},
	} {
		if err := dhcpOneLeaseVerdict(tc.log); (err == nil) != tc.ok {
			t.Errorf("verdict %v, want ok %v for\n%s", err, tc.ok, tc.log)
		}
	}
}
