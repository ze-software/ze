// Design: docs/architecture/meta/role.md -- the state of one run of the plugin
// Related: run.go -- roleRun, the state these helpers reach

package role

import (
	"context"
	"log/slog"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// testRun is the run the unit tests of this package drive one after the other:
// each test installs what it needs and clears it. A test of two runs builds its
// own (run_twice_test.go). The functions at the end of this file call the method
// of testRun with the same name.
var testRun = newRoleRun(slog.New(hostLogHandler{}))

// hostLogHandler sends each record to the logger ConfigureLogger set last, so a
// test that captures the log also captures what testRun logs.
type hostLogHandler struct{}

func (hostLogHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return logger().Enabled(ctx, level)
}

func (hostLogHandler) Handle(ctx context.Context, record slog.Record) error { //nolint:gocritic // hugeParam: the slog.Handler signature
	return logger().Handler().Handle(ctx, record)
}

func (hostLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return logger().Handler().WithAttrs(attrs)
}

func (hostLogHandler) WithGroup(name string) slog.Handler {
	return logger().Handler().WithGroup(name)
}

// resetDropWarnedForTest re-arms the WARN latches and clears the rolling drop
// window so a test starts from a clean state.
func resetDropWarnedForTest() {
	for i := range testRun.dropWarned {
		testRun.dropWarned[i].Store(false)
	}
	testRun.dropTrackerMu.Lock()
	testRun.dropTracker.Store(nil)
	testRun.dropTableFullMinute.Store(0)
	testRun.dropTrackerMu.Unlock()
}

// resetRoleMismatchesForTest clears recorded Role Mismatch verdicts.
func resetRoleMismatchesForTest() {
	testRun.filterMu.Lock()
	testRun.filterRoleMismatches = nil
	testRun.filterMu.Unlock()
}

func pruneLearnedRoles() {
	testRun.pruneLearnedRoles()
}

func forgetRemovedPeer(peer filterapi.PeerFilterInfo, removed uint64) {
	testRun.forgetRemovedPeer(peer, removed)
}

func recordLearnedRole(peerID, group, remoteRole string, opened uint64) string {
	return testRun.recordLearnedRole(peerID, group, remoteRole, opened)
}

func getFilterConfig(addr, name, group string) (cfg *peerRoleConfig, remoteRole string) {
	return testRun.getFilterConfig(addr, name, group)
}

func remoteRoleRecorded(addr, name string) bool {
	return testRun.remoteRoleRecorded(addr, name)
}

func applyValidateOpen(peerConfigs map[string]*peerRoleConfig, nameToIP map[string]string, input *sdk.ValidateOpenInput) *sdk.ValidateOpenOutput {
	return testRun.applyValidateOpen(peerConfigs, nameToIP, input)
}

func handleRoleStructuredEvents(events []any) error {
	return testRun.handleRoleStructuredEvents(events)
}

func handleRoleEvent(event string) error {
	return testRun.handleRoleEvent(event)
}

func decideOTCIngress(src filterapi.PeerFilterInfo, payload []byte) otcIngressDecision {
	return testRun.decideOTCIngress(src, payload)
}

func resolveSrcRole(meta map[string]any, srcCfg *peerRoleConfig) string {
	return testRun.resolveSrcRole(meta, srcCfg)
}

func resolvePeerRole(capRole string, cfg *peerRoleConfig) string {
	return testRun.resolvePeerRole(capRole, cfg)
}

func OTCEgressFilter(src, dest filterapi.PeerFilterInfo, payload []byte, meta map[string]any, mods *filterapi.ModAccumulator) bool {
	return testRun.OTCEgressFilter(src, dest, payload, meta, mods)
}

func evaluateRoleFilter(route *sdk.FilterRoute) (*sdk.FilterUpdateOutput, error) {
	return testRun.evaluateRoleFilter(route)
}

func installUpstreamSet(set upstreamSet) {
	testRun.installUpstreamSet(set)
}

func evaluateUpstream(route *sdk.FilterRoute) (*sdk.FilterUpdateOutput, error) {
	return testRun.evaluateUpstream(route)
}

func deriveUpstreamSet(bgpSubtree, policyRoot map[string]any) (upstreamSet, error) {
	return testRun.deriveUpstreamSet(bgpSubtree, policyRoot)
}

func loadDropTable() dropTable {
	return testRun.loadDropTable()
}

func recentDropsSnapshot(now time.Time) []roleDropSample {
	return testRun.recentDropsSnapshot(now)
}

func recordDrop(r dropReason, peer netip.Addr, peerRole string) {
	testRun.recordDrop(r, peer, peerRole)
}

func answerRuntimeDoctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	return testRun.answerRuntimeDoctorCheck(name)
}

func parseRoleContainer(roleMap map[string]any) *peerRoleConfig {
	return testRun.parseRoleContainer(roleMap)
}

func extractPeerRoleConfigs(jsonStr string) (map[string]*peerRoleConfig, map[string]string) {
	return testRun.extractPeerRoleConfigs(jsonStr)
}

func extractRoleCapabilities(jsonStr string) []sdk.CapabilityDecl {
	return testRun.extractRoleCapabilities(jsonStr)
}

func rolelessPeers(bgpSubtree map[string]any) ([]string, error) {
	return testRun.rolelessPeers(bgpSubtree)
}

func newRoleConfigTx(notifier filterapi.DefinitionNotifier) *roleConfigTx {
	return testRun.newRoleConfigTx(notifier)
}

func installRoleConfig(published *filterapi.DefinitionPublisher[roleConfig], cfg roleConfig) error {
	return testRun.installRoleConfig(published, cfg)
}

func parseRoleConfig(sections []sdk.ConfigSection) (roleConfig, bool, error) {
	return testRun.parseRoleConfig(sections)
}

func publishRoleConfig(cfg roleConfig) {
	testRun.publishRoleConfig(cfg)
}

func installedRoleConfig() roleConfig {
	return testRun.installedRoleConfig()
}
