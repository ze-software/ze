# A state is announced before the system holds it

A component announces a state (an address, a route, a role) as soon as it has
asked for it, while the layer that installs it runs later on its own worker.
Peers act on the announcement before the state exists.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-10-30 | spec-vrrp-owner-arp-rfc-defects (found, not caused) | `doInstallVIPs` then `AnnounceFailover` (`internal/plugins/vrrp/instance.go`); `installVIPs` is the asynchronous `iface.RegisterOwnedAddresses` | An owner at boot sends its gratuitous ARP or unsolicited NA before the reconcile installs the address, against RFC 9568 8.1.2 and 8.2.2 (RFC9568-8.1.2-2, -8.2.2-4) | open: gate the first announcement on the reconcile having installed the addresses, or install synchronously for VRRP |
| 2026-11-15 | - | VRRP IPv6 unsolicited NA burst (`transport/announce.go` `runBurst`, `backend_linux.go` `sendNALocked`) after `InstallVIPs` | The virtual link-local lands through an asynchronous reconcile and `AnnounceMaster` runs at once, so each of the 3 sends, 100 ms apart, can fail `ErrNoLinkLocal` (counted `no-link-local`) and the burst is never retried: a failover can send no NA at all. `TestIntegrationNAOnWire` waits for the link-local first, so it never runs the production order. Read, not run | open: send the burst once the link-local is installed, tested in the production order |
| 2026-12-11 | cli-command-rationalization-families (found, not caused) | OSPF `drainOSPFStop`, `activateStopDrain` (`drain.go`), `nextOwnSequenceForce` (`lsdb`), `processSummary` | A drained Router-LSA (v3 also Intra-Area-Prefix-LSA) refused inside MinLSInterval waits for the 1 s ticker, so 0xffff floods ~6 s late or never before a short `drain-on-shutdown` wait (timed from activation) ends, while `show ospf` says active. Evidence: tmp/session/2026-12-11-084657/scratch/report-ospf-drain-defect.md | open: serialize self-origination; start the wait once the drained LSAs are installed |
