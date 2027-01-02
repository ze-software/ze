// Design: docs/functional-tests.md -- VPP firewall link-hold wiring fixtures
// Related: vpp_fixture_firewall_wait.go -- shared stub/daemon rig and interface event observer
// Related: vpp_fixture_firewall_wait_log.go -- stub JSONL log parsers and ordering assertions
// Related: vpp_fixture_firewall_wait_drivers.go -- boot, commit, restart, pending, and plugin-restart drivers
// Related: vpp_fixture_firewall_wait_fault_drivers.go -- late-refusal, external-VPP, and unanswered-ACL drivers
// Related: vpp_fixture_firewall_mac_match.go -- drivers for an interface that finds its port by mac match

package fixture

func init() {
	Register("vpp/vpp-firewall-links-wait-boot", vppFWLinksWaitBoot)
	Register("vpp/vpp-firewall-links-wait-commit", vppFWLinksWaitCommit)
	Register("vpp/vpp-firewall-links-wait-restart", vppFWLinksWaitRestart)
	Register("vpp/vpp-firewall-pending", vppFWPending)
	Register("vpp/vpp-firewall-none-no-wait", vppFWNoneNoWait)
	Register("vpp/vpp-firewall-late-refusal", vppFWLateRefusal)
	Register("vpp/vpp-firewall-links-wait-plugin-restart", vppFWLinksWaitPluginRestart)
	Register("vpp/vpp-firewall-external-commits", vppFWExternalCommits)
	Register("vpp/vpp-firewall-one-unanswered", vppFWOneUnanswered)
	Register("vpp/firewall-vpp-follows-mac-match", vppFWFollowsMACMatch)
	Register("vpp/firewall-vpp-card-arrives", vppFWCardArrives)
	Register("vpp/vpp-link-follows-the-cable", vppLinkFollowsTheCable)
	Register(vppFWObserverFixture, vppFWIfaceObserver)
}
