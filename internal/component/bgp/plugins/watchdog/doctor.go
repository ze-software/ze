// Design: docs/architecture/doctor-and-health-checks.md -- runtime and config doctor checks for bgp-watchdog.
// Related: watchdog.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: register.go -- post-config DoctorCheckDef registration.
// Related: register_doctor_codes.go -- doctor diagnostic codes owned by bgp-watchdog.

package watchdog

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/doctorcode"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	watchdogPluginName        = "bgp-watchdog"
	watchdogRuntimeDoctorName = "bgp-watchdog-runtime"
	watchdogConfigDoctorName  = "bgp-watchdog-routes"

	// Shared canonical code registered by bgp-rib and also reported by bgp-watchdog (AC-18).
	codeDoctorBGPSessionReadyFailed = doctorcode.SessionReadyFailed

	fixShowDoctor         = "ze show doctor"
	fixShowErrors         = "ze show errors"
	fixConfigValidate     = "ze config validate"
	fixShowBGPPeerPrefix  = "ze show bgp peer | limit ip "
	fixResetBGPPeerPrefix = "ze request peer "
	fixResetBGPPeerSuffix = " teardown 4"
)

var errWatchdogInvalidBGPConfigJSON = errors.New("bgp-watchdog: invalid bgp configuration JSON")

// sessionReadyFailure records a peer whose session-ready report is still owed
// because delivery to the engine failed. Guarded by watchdogServer.mu.
type sessionReadyFailure struct {
	session uint64
	reason  string
}

type sessionReadySample struct {
	peer    string
	failure sessionReadyFailure
}

// fixResetBGPPeer returns the command that resets the session of peer, alone on
// one line. Only a new session sends the owed session-ready report again.
func fixResetBGPPeer(peer string) string {
	var tb textbuf.Buffer
	return tb.Str(fixResetBGPPeerPrefix).Str(peer).Str(fixResetBGPPeerSuffix).String()
}

// watchdogDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-watchdog.
func watchdogDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  watchdogRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBGPSessionReadyFailed,
		},
	}}
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-watchdog.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (s *watchdogServer) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != watchdogRuntimeDoctorName {
		return nil, opererr.New(
			"bgp-watchdog has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-watchdog.",
			fixShowDoctor,
		)
	}
	return s.runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports live bgp-watchdog runtime health findings for
// AC-18 (peers whose session-ready report is still owed). Safe for concurrent use.
func (s *watchdogServer) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	s.mu.RLock()
	samples := make([]sessionReadySample, 0, len(s.owedSessionReady))
	for peer, failure := range s.owedSessionReady {
		samples = append(samples, sessionReadySample{peer: peer, failure: failure})
	}
	s.mu.RUnlock()

	if len(samples) == 0 {
		return nil
	}

	slices.SortFunc(samples, func(a, b sessionReadySample) int {
		return strings.Compare(a.peer, b.peer)
	})

	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(samples))
	for _, sample := range samples {
		var tb textbuf.Buffer
		tb.Str("bgp-watchdog session-ready report for peer ").Str(sample.peer).
			Str(" is still owed")
		if sample.failure.reason != "" {
			tb.Str(" (").Str(sample.failure.reason).Byte(')')
		}
		tb.Str("; the peer's live forwards stay fenced and delayed behind replay.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPSessionReadyFailed,
			Severity: string(diagnostic.SeverityWarning),
			Message:  tb.String(),
			Fix:      fixResetBGPPeer(sample.peer),
		})
	}
	return findings
}

// recordSessionReadyFailure records peer as owing a session-ready report, logs
// under codeDoctorBGPSessionReadyFailed, and raises a transient event through
// issuequeue (AC-18). Safe for concurrent use.
func (s *watchdogServer) recordSessionReadyFailure(peer string, session uint64, err error) {
	reason := ""
	if err != nil {
		reason = err.Error()
	}

	s.mu.Lock()
	if s.owedSessionReady == nil {
		s.owedSessionReady = make(map[string]sessionReadyFailure)
	}
	s.owedSessionReady[peer] = sessionReadyFailure{session: session, reason: reason}
	s.mu.Unlock()

	fix := fixResetBGPPeer(peer)
	var msgBuf textbuf.Buffer
	msgBuf.Str("bgp-watchdog session-ready report for peer ").Str(peer).Str(" failed")
	if reason != "" {
		msgBuf.Str(" (").Str(reason).Byte(')')
	}
	msgBuf.Str("; the peer's live forwards stay fenced and delayed behind replay")
	msg := fitReportText(msgBuf.String(), rpc.ReportMessageMax)
	subject := fitReportText(peer, rpc.ReportSubjectMax)

	reportErr := s.issues.RaiseError(codeDoctorBGPSessionReadyFailed, subject, msg, fix, func(cbErr error) {
		logger().Warn("watchdog: failed to report session-ready failure to daemon",
			"code", codeDoctorBGPSessionReadyFailed,
			"fix", fix,
			"peer", peer,
			"session", session,
			"error", cbErr)
	})
	logger().Warn("plugin session ready failed",
		"code", codeDoctorBGPSessionReadyFailed,
		"fix", fix,
		"peer", peer,
		"session", session,
		"error", err,
		issuequeue.Outcome(reportErr))
}

// clearSessionReadyFailure removes any recorded owed session-ready failure for
// peer after a successful report or peer reset. Safe for concurrent use.
func (s *watchdogServer) clearSessionReadyFailure(peer string) {
	s.mu.Lock()
	delete(s.owedSessionReady, peer)
	s.mu.Unlock()
}

// reportSendRefused logs and raises a transient event under
// codeDoctorBGPWatchdogRefused when the engine refuses one or more watchdog
// route commands for a peer and pool (AC-56). Safe for concurrent use.
func (s *watchdogServer) reportSendRefused(peer, pool, action string, count int, err error) {
	endpoint := s.endpointName
	if endpoint == "" {
		endpoint = watchdogPluginName
	}
	fix := watchdogRefusedFix(peer, endpoint, err)

	var msgBuf textbuf.Buffer
	msgBuf.Str("bgp-watchdog: engine refused ").Str(action)
	if count > 1 {
		msgBuf.Str(" of ").Int(int64(count)).Str(" routes")
	}
	msgBuf.Str(" for peer ").Str(peer)
	if pool != "" {
		msgBuf.Str(" pool ").Str(pool)
	}
	if err != nil {
		msgBuf.Str(" (").Err(err).Byte(')')
	}
	msgBuf.Str("; peer route state does not match watchdog pool state")
	msg := fitReportText(msgBuf.String(), rpc.ReportMessageMax)

	var subjBuf textbuf.Buffer
	subjBuf.Str(peer)
	if pool != "" {
		subjBuf.Byte('/').Str(pool)
	}
	subject := fitReportText(subjBuf.String(), rpc.ReportSubjectMax)

	reportErr := s.issues.RaiseError(codeDoctorBGPWatchdogRefused, subject, msg, fix, func(cbErr error) {
		logger().Warn("watchdog: failed to report route refusal to daemon",
			"code", codeDoctorBGPWatchdogRefused,
			"fix", fix,
			"peer", peer,
			"pool", pool,
			"action", action,
			"error", cbErr)
	})
	logger().Warn("update-route failed",
		"code", codeDoctorBGPWatchdogRefused,
		"fix", fix,
		"peer", peer,
		"pool", pool,
		"action", action,
		"refused", count,
		"error", err,
		issuequeue.Outcome(reportErr))
}

// isBusGrantRefusal reports whether err indicates the engine refused the
// watchdog route because of a bus permission or receive filter rule.
func isBusGrantRefusal(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	for _, needle := range []string{
		"bus send refused",
		"bus filter",
		"bus grant",
		"bus receive",
		"receive > from",
		"send > to",
		"receive allow-list",
		"send allow-list",
		"not permitted to send",
		"cannot send bgp:update",
		"cannot receive bgp:update",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

// watchdogRefusedFix returns the exact fixing line for a refused watchdog
// route send. When a bus grant caused the refusal, it returns the peer/group
// bus receive grant line permitting bgp:update from endpoint.
func watchdogRefusedFix(peer, endpoint string, err error) string {
	if isBusGrantRefusal(err) {
		var tb textbuf.Buffer
		return tb.Str("bus { receive { allow bgp:update; message bgp:update { from /bus/endpoint/").
			Str(endpoint).Str("; } } }").String()
	}
	if peer != "" {
		return fixShowBGPPeerPrefix + peer
	}
	return fixShowErrors
}

// checkWatchdogRoutesConfig inspects the pruned BGP config tree for configured
// watchdog routes carrying duplicate keys or unknown address families (AC-57).
func checkWatchdogRoutesConfig(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	if ctx.Tree == nil {
		return nil
	}
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPWatchdogRouteDropped,
			Severity: string(diagnostic.SeverityError),
			Message:  "bgp-watchdog: could not inspect watchdog routes because the doctor runner passed an unexpected config tree type.",
			Fix:      fixConfigValidate,
		}}
	}
	if tree == nil {
		return nil
	}
	if tree.GetContainer(configRootBGP) == nil {
		return nil
	}
	bgpSubtree, err := watchdogBGPSubtreeFromTree(tree)
	if err != nil {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPWatchdogRouteDropped,
			Severity: string(diagnostic.SeverityError),
			Message: textbuf.New().
				Str("bgp-watchdog: could not inspect watchdog routes because the bgp configuration could not be read: ").
				Err(err).Byte('.').String(),
			Fix: fixConfigValidate,
		}}
	}
	if bgpSubtree == nil {
		return nil
	}
	return watchdogRouteConfigFindings(bgpSubtree)
}

func watchdogBGPSubtreeFromTree(tree *config.Tree) (map[string]any, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, err
	}
	clone := tree.Clone()
	config.PruneInactive(clone, schema)

	sections, err := config.BuildPluginConfigSections(clone.ToPluginMap(), []string{configRootBGP})
	if err != nil {
		return nil, err
	}
	for _, section := range sections {
		if section.Root != configRootBGP {
			continue
		}
		bgpSubtree, ok := configjson.ParseBGPSubtree(section.Data)
		if !ok {
			return nil, errWatchdogInvalidBGPConfigJSON
		}
		return bgpSubtree, nil
	}
	return map[string]any{}, nil
}

// watchdogRouteConfigFindings walks all standalone and grouped peers in
// bgpSubtree, checking global, group-level, and peer-level update blocks in
// order, and returns an error diagnostic under
// codeDoctorBGPWatchdogRouteDropped for every watchdog route with an unknown
// address family or a duplicate route key within its peer and pool.
func watchdogRouteConfigFindings(bgpSubtree map[string]any) []rpc.DoctorCheckDiagnostic {
	var findings []rpc.DoctorCheckDiagnostic
	globalUpdateMap, _ := getMap(bgpSubtree, "update")

	if peerMap, ok := getMap(bgpSubtree, "peer"); ok {
		findings = append(findings, watchdogPeerMapRouteFindings(peerMap, globalUpdateMap, "", nil)...)
	}
	if groupsMap, ok := getMap(bgpSubtree, "group"); ok {
		for _, groupName := range slices.Sorted(maps.Keys(groupsMap)) {
			groupMap, ok := groupsMap[groupName].(map[string]any)
			if !ok {
				continue
			}
			peerMap, ok := getMap(groupMap, "peer")
			if !ok {
				continue
			}
			findings = append(findings, watchdogPeerMapRouteFindings(peerMap, globalUpdateMap, groupName, groupMap)...)
		}
	}
	return findings
}

// watchdogPeerMapRouteFindings checks each peer of peerMap over the layers the
// pools take (peerUpdateLayers). groupMap is nil for standalone peers.
func watchdogPeerMapRouteFindings(peerMap, globalUpdateMap map[string]any, groupName string, groupMap map[string]any) []rpc.DoctorCheckDiagnostic {
	var findings []rpc.DoctorCheckDiagnostic
	for _, peerName := range slices.Sorted(maps.Keys(peerMap)) {
		peerTree, ok := peerMap[peerName].(map[string]any)
		if !ok {
			continue
		}
		peerAddr := extractRemoteIP(peerTree)
		if peerAddr == "" {
			continue
		}
		seenByPool := make(map[string]map[string]struct{})
		for _, layer := range peerUpdateLayers(peerName, peerTree, globalUpdateMap, groupName, groupMap) {
			findings = append(findings, watchdogUpdateMapRouteFindings(layer, peerName, peerAddr, seenByPool)...)
		}
	}
	return findings
}

// watchdogUpdateMapRouteFindings checks the update blocks of one layer of one
// peer. seenByPool carries the route keys of the peer's earlier layers.
func watchdogUpdateMapRouteFindings(layer updateLayer, peerName, peerAddr string, seenByPool map[string]map[string]struct{}) []rpc.DoctorCheckDiagnostic {
	var findings []rpc.DoctorCheckDiagnostic
	for _, updateKey := range slices.Sorted(maps.Keys(layer.blocks)) {
		updateTree, ok := layer.blocks[updateKey].(map[string]any)
		if !ok {
			continue
		}
		wdMap, ok := getMap(updateTree, "watchdog")
		if !ok {
			continue
		}
		wdName := getString(wdMap, "name")
		if wdName == "" {
			continue
		}
		rows, err := configorder.Entries(updateTree, "nlri", "name")
		if err != nil {
			findings = append(findings, watchdogNLRIRefusal(peerAddr, wdName, err))
			continue
		}
		seen := seenByPool[wdName]
		if seen == nil {
			seen = make(map[string]struct{})
			seenByPool[wdName] = seen
		}
		for _, row := range rows {
			famStr, err := nlriFamilyName(row)
			if err != nil {
				findings = append(findings, watchdogNLRIRefusal(peerAddr, wdName, err))
				continue
			}
			if _, ok := family.LookupFamily(famStr); !ok {
				routeDesc := formatUnknownFamilyRouteDesc(famStr, row.Map)
				var tb textbuf.Buffer
				tb.Str("bgp-watchdog: peer ").Str(peerAddr).
					Str(" watchdog ").Str(wdName).
					Str(" route ").Str(routeDesc).
					Str(" uses unknown address family ").Quoted(famStr).
					Str(", so the route cannot be tracked or advertised. ").
					Str(peerHeldText(peerName, removeRouteText(layer.where)))
				findings = append(findings, rpc.DoctorCheckDiagnostic{
					Code:     codeDoctorBGPWatchdogRouteDropped,
					Severity: string(diagnostic.SeverityError),
					Message:  tb.String(),
					Fix:      fixConfigValidate,
				})
				continue
			}
			nlri, err := readWatchdogNLRI(famStr, row.Map)
			if err != nil {
				findings = append(findings, watchdogNLRIRefusal(peerAddr, wdName, err))
				continue
			}
			if nlri.Operation != nlriOpAdd {
				continue
			}
			for _, prefix := range nlri.Prefixes {
				normPrefix := prefix.String()
				key := watchdogRouteKey(normPrefix, nlri.RD, 0)
				if _, dup := seen[key]; dup {
					var tb textbuf.Buffer
					tb.Str("bgp-watchdog: peer ").Str(peerAddr).
						Str(" watchdog ").Str(wdName).
						Str(" has duplicate route ").Str(normPrefix).
						Str(" (").Str(key).
						Str("), so the duplicate route cannot be tracked independently. ").
						Str(peerHeldText(peerName, removeCopyText(layer.where)))
					findings = append(findings, rpc.DoctorCheckDiagnostic{
						Code:     codeDoctorBGPWatchdogRouteDropped,
						Severity: string(diagnostic.SeverityError),
						Message:  tb.String(),
						Fix:      fixConfigValidate,
					})
					continue
				}
				seen[key] = struct{}{}
			}
		}
	}
	return findings
}

// peerHeldText ends the finding of a duplicate or unknown-family route: the
// start leaves the peer down (watchdogPeerHolds) until the operator does what
// remedy says (removeCopyText or removeRouteText).
func peerHeldText(peerName, remedy string) string {
	return textbuf.New().Str("Ze does not start peer ").Str(peerName).Str(": ").
		Str(remedy).Byte('.').String()
}

func watchdogNLRIRefusal(peer, pool string, err error) rpc.DoctorCheckDiagnostic {
	var tb textbuf.Buffer
	tb.Str("bgp-watchdog: peer ").Str(peer).Str(" watchdog ").Str(pool).
		Str(" has invalid NLRI (").Err(err).
		Str("), so the route cannot be tracked or advertised.")
	return rpc.DoctorCheckDiagnostic{
		Code:     codeDoctorBGPWatchdogRouteDropped,
		Severity: string(diagnostic.SeverityError),
		Message:  tb.String(),
		Fix:      fixConfigValidate,
	}
}

func fitReportText(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	const suffix = "..."
	if maxBytes <= len(suffix) {
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return s[:cut]
	}
	cut := maxBytes - len(suffix)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + suffix
}
