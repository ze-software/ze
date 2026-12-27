// Design: docs/features/ai-first.md -- the readiness checks the BGP engine owns
// Overview: register.go -- the init() that installs every entry below
// Related: bfd_strict_doctor.go, filter_reference_doctor.go -- the two siblings register.go installs on their own
// Related: internal/component/doctor/doctor.go -- the runner that reads the registry
//
// A doctor check belongs to the package that owns the runtime dependency it
// probes (ai/patterns/registration.md, "Doctor Check Registry"). These checks
// probe BGP configuration, so dropping the BGP engine from a build drops them
// with it rather than leaving `ze doctor` calling into a component that is not
// there.
//
// They arrive from internal/component/doctor, where the runner called each one
// by name. The Order of each entry reproduces the position it held in that
// sequence: an entry the runner called BEFORE its registry dispatch keeps a
// low order, and one it called after keeps an order on the 2100 scale the
// doctor-owned table already uses. What the phase guarantees is that the config
// is loaded; order inside a phase decides only the order the diagnostics print
// in.
//
// Every one of them is unreachable on a build without the ze_bgp tag, because
// `ze-bgp-conf.yang` is registered from internal/component/bgp/yang, which only
// all_ze_bgp.go imports. Such a build refuses a configuration carrying a `bgp`
// block before any check sees it, so moving them behind the same tag drops
// nothing an operator could have been told.

package bgpconfig

import (
	"errors"
	"os"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// doctorComponentBGP names this package as the owner of every check it
// registers, here and in bfd_strict_doctor.go and filter_reference_doctor.go.
const doctorComponentBGP = "bgp"

// doctorDependencyConfigTree names the config tree as the one thing a check
// reads; the registry publishes it as the check's dependency.
const doctorDependencyConfigTree = "config-tree"

// diagnosticBGPPeerConfig names a peer configuration the engine refuses.
const diagnosticBGPPeerConfig = "doctor-config-bgp-peer"

// diagnosticBGPMD5 names a TCP-MD5 configuration fault an operator sees in
// `ze doctor` output.
const diagnosticBGPMD5 = reactor.CodeDoctorBGPMD5

// captureDirPerm mirrors the mode the reactor uses (reactor/capture_replay.go,
// captureDirPerm): a capture file holds a peer's routing data, so the directory
// is not world-readable. The probe below creates the directory exactly as the
// daemon does, so it must create it with the same mode.
const captureDirPerm = 0o750

// bgpDoctorChecks are the readiness checks this package owns, in the order the
// doctor runner ran them.
var bgpDoctorChecks = []diagnostic.DoctorCheck{{
	Name:  "bgp-policy-absence",
	Phase: diagnostic.DoctorPhasePostConfig,
	Order: 112, Component: doctorComponentBGP,
	Dependencies: []string{doctorDependencyConfigTree},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{diagnostic.CodeDoctorBGPLearnedExportNoPolicy, reactor.CodeDoctorBGPRFC8212NoPolicy},
	Check:        doctorCheckBGPPolicyAbsences,
}, {
	Name:         "bgp-peer-config",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        110,
	Component:    doctorComponentBGP,
	Dependencies: []string{doctorDependencyConfigTree},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{diagnosticBGPPeerConfig},
	Check:        doctorCheckBGPPeerConfig,
}, {
	Name:         "bgp-md5",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2120,
	Component:    doctorComponentBGP,
	Dependencies: []string{"kernel"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{diagnosticBGPMD5},
	Check:        doctorCheckBGPMD5,
}, {
	Name:         "bgp-capture-directory",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2280,
	Component:    doctorComponentBGP,
	Dependencies: []string{"filesystem"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{reactor.CodeDoctorBGPCaptureDirectory},
	Check:        doctorCheckBGPCaptureDirectory,
}, {
	// The checks of config_findings_doctor.go, each over the peers and groups
	// the daemon builds from the same tree.
	Name:         "bgp-prefix-data",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        114,
	Component:    doctorComponentBGP,
	Dependencies: []string{doctorDependencyConfigTree},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{reactor.CodeDoctorBGPPrefixStale},
	Check:        doctorCheckBGPPrefixData,
}, {
	Name:         "bgp-peer-complete",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        111,
	Component:    doctorComponentBGP,
	Dependencies: []string{doctorDependencyConfigTree},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{reactor.CodeDoctorBGPPeerIncomplete},
	Check:        doctorCheckBGPPeerComplete,
}, {
	Name:         "bgp-dynamic-group",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        115,
	Component:    doctorComponentBGP,
	Dependencies: []string{doctorDependencyConfigTree},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{reactor.CodeDoctorBGPDynamicPeerRefused},
	Check:        doctorCheckBGPDynamicGroup,
}, {
	Name:         "bgp-bfd-auth",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        747,
	Component:    doctorComponentBGP,
	Dependencies: []string{doctorDependencyConfigTree},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{reactor.CodeDoctorBGPBFDEBGPNoAuth},
	Check:        doctorCheckBGPBFDAuth,
}, {
	Name:         "bgp-default-originate",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        116,
	Component:    doctorComponentBGP,
	Dependencies: []string{doctorDependencyConfigTree},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{reactor.CodeDoctorBGPDefaultOriginateNotSent},
	Check:        doctorCheckBGPDefaultOriginate,
}, {
	Name:         "bgp-route-server-attach",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        117,
	Component:    doctorComponentBGP,
	Dependencies: []string{doctorDependencyConfigTree},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{reactor.CodeDoctorBGPRouteServerNotAttached},
	Check:        doctorCheckBGPRouteServerAttach,
}, {
	Name:         statementMEDExportCheckName,
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2146,
	Component:    doctorComponentBGP,
	Dependencies: []string{doctorDependencyConfigTree},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeDoctorBGPModifyMEDIgnored},
	Check:        doctorCheckBGPStatementMEDExport,
}}

// registerBGPDoctorChecks installs every entry above. A refusal is a programmer
// error in the table beside it -- a duplicate name, a phase that does not
// exist, a code without the doctor prefix -- and none of them can be reached
// from a config or a peer, so it stops the process rather than leaving
// `ze doctor` quietly short of a check (doctorRegistrationFailed, register.go).
func registerBGPDoctorChecks() {
	for i := range bgpDoctorChecks {
		if err := diagnostic.RegisterDoctorCheck(bgpDoctorChecks[i]); err != nil {
			doctorRegistrationFailed(bgpDoctorChecks[i].Name, err)
		}
	}
}

// doctorTree answers the config tree a registered check reads.
//
// A nil Tree is a legitimate value: the missing-config phase runs with no
// config loaded. A Tree that holds something other than *config.Tree can only
// come from a runner defect, so it panics rather than returning a nil tree the
// check would read as "no config" (docs/contributing/ze-go-style.md, "A zero
// value is never an answer").
func doctorTree(ctx diagnostic.DoctorCheckContext) *config.Tree {
	if ctx.Tree == nil {
		return nil
	}
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		panic("BUG: doctor check context carries a tree that is not *config.Tree")
	}
	return tree
}

// doctorCheckBGPPeerConfig runs the engine's own peer resolution over the tree,
// so `ze doctor` refuses exactly the configurations the daemon refuses.
//
// The tree is CLONED before it is handed over. config.PruneInactive is
// documented at internal/component/config/prune.go as "modified in place. Call
// on a clone if the original must be preserved", and the doctor runner shares
// one tree across every later check: validating in place silently deleted each
// `inactive:` peer from underneath them.
//
// The severity is ERROR, so the report is not ready and `ze doctor` exits 1
// (owner decision, 2026-07-27). The daemon will not start on this config, and a
// readiness check that answers "ready" for a config the engine refuses is the
// operator trap this check exists to close.
func doctorCheckBGPPeerConfig(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree := doctorTree(ctx)
	blocks := config.BGPBlocks(tree)
	if len(blocks) == 0 {
		return nil
	}
	if err := validateInstanceBGPBlocks(tree); err != nil {
		return []diagnostic.Diagnostic{bgpPeerConfigDiagnostic(err)}
	}
	// A peer/group name collision and a single peer inside a dynamic group's
	// range are isolated per-peer at startup and reported by checks of their own
	// (CodeDoctorBGPPeerGroupNameCollision, CodeDoctorBGPPeerInDynamicRange;
	// 2026-12-01 ruling), so the read-only peer build is run here rather than
	// the commit-strict validatePeersFromTree gate.
	for _, block := range blocks {
		var err error
		if block.Instance == "" {
			_, _, err = peersAndDynamicGroupsCollected(tree.Clone(), nil)
		} else {
			_, _, _, err = buildPeerPopulationsCollectedInInstance(scopedTreeForBlock(tree, block), block.Instance, nil)
		}
		if err != nil {
			return []diagnostic.Diagnostic{bgpPeerConfigDiagnostic(err)}
		}
	}
	return nil
}

func bgpPeerConfigDiagnostic(err error) diagnostic.Diagnostic {
	fix := "ze config edit <file>"
	if cause, ok := errors.AsType[*opererr.Error](err); ok {
		fix = cause.Fix()
	}
	var tb textbuf.Buffer
	return diagnostic.Diagnostic{
		Code:     diagnosticBGPPeerConfig,
		Severity: diagnostic.SeverityError,
		Message:  tb.Str("bgp peer configuration rejected (the daemon will not start on it): ").Err(err).String(),
		Fix:      fix,
	}
}

// doctorCheckBGPMD5 reports the first peer or group that asks for TCP MD5 on a
// platform whose kernel cannot sign the segments. One finding is enough: the
// platform, not the peer, is what the operator has to change.
func doctorCheckBGPMD5(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	if network.TCPMD5Supported() {
		return nil
	}
	tree := doctorTree(ctx)
	blocks := config.BGPBlocks(tree)
	if len(blocks) == 0 {
		return nil
	}

	var tb textbuf.Buffer
	suffix := func(instance string) {
		if instance != "" {
			tb.Str(" in network instance ").Str(instance)
		}
	}
	for _, block := range blocks {
		for _, p := range block.Tree.GetListOrdered("peer") {
			if md5Configured(nil, p.Value) {
				tb.Reset().Str("BGP peer ").Str(p.Key)
				suffix(block.Instance)
				return []diagnostic.Diagnostic{md5Unsupported(&tb)}
			}
		}
		for _, g := range block.Tree.GetListOrdered("group") {
			if md5Configured(nil, g.Value) {
				tb.Reset().Str("BGP group ").Str(g.Key)
				suffix(block.Instance)
				return []diagnostic.Diagnostic{md5Unsupported(&tb)}
			}
			for _, p := range g.Value.GetListOrdered("peer") {
				if md5Configured(g.Value, p.Value) {
					tb.Reset().Str("BGP peer ").Str(g.Key).Byte('/').Str(p.Key)
					suffix(block.Instance)
					return []diagnostic.Diagnostic{md5Unsupported(&tb)}
				}
			}
		}
	}
	return nil
}

// md5Unsupported completes the message the caller has started with the subject
// name, so every arm of the walk above states the fault in one wording.
func md5Unsupported(tb *textbuf.Buffer) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{
		Code:     diagnosticBGPMD5,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.Str(" requires TCP MD5 but platform does not support it. Run this peering on Linux with the configured key and check the configuration there.").String(),
		Fix:      "ze doctor config <file>",
	}
}

// md5Configured reports whether a node asks for TCP MD5, reading the group's
// value when the peer states none. The group is the only level a peer inherits
// from here, which is the same imprecision the AS112 coordination check accepts.
func md5Configured(parent, node *config.Tree) bool {
	if password, ok := md5Password(node); ok {
		return password != ""
	}
	password, ok := md5Password(parent)
	return ok && password != ""
}

// md5Password answers the `connection { md5 { password ... } }` leaf of one node.
func md5Password(node *config.Tree) (string, bool) {
	if node == nil {
		return "", false
	}
	connection := node.GetContainer("connection")
	if connection == nil {
		return "", false
	}
	md5 := connection.GetContainer("md5")
	if md5 == nil {
		return "", false
	}
	return md5.Get("password")
}

// doctorCheckBGPCaptureDirectory reports every peer whose capture is enabled but
// whose capture directory cannot be written.
//
// It probes only peers that opted in. A disabled capture names no dependency, so
// a directory that does not exist is not a finding.
func doctorCheckBGPCaptureDirectory(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree := doctorTree(ctx)
	blocks := config.BGPBlocks(tree)
	if len(blocks) == 0 {
		return nil
	}
	var diags []diagnostic.Diagnostic
	seen := make(map[string]bool)

	probe := func(opPath, peerName string, peer *config.Tree) {
		capture := peer.GetContainer("capture")
		if !captureEnabled(capture) {
			return
		}
		dir := reactor.DefaultCaptureDirectory
		if configured, ok := capture.Get("directory"); ok && configured != "" {
			dir = configured
		}
		if dir == "" || seen[dir] {
			return
		}
		seen[dir] = true
		if err := probeCaptureDirectory(dir); err != nil {
			var tb textbuf.Buffer
			diags = append(diags, diagnostic.Diagnostic{
				Code:     reactor.CodeDoctorBGPCaptureDirectory,
				Fix:      "set " + opPath + " peer " + peerName + " capture directory <writable-path>",
				Severity: diagnostic.SeverityWarning,
				Message: tb.Str(opPath).Str(" peer ").Str(peerName).
					Str(" enables protocol event capture but its directory is not usable: ").
					Str(dir).Str(": ").Err(err).String(),
				Path: dir,
			})
		}
	}

	for _, block := range blocks {
		for _, p := range block.Tree.GetListOrdered("peer") {
			probe(block.OperatorPath, p.Key, p.Value)
		}
		for _, g := range block.Tree.GetListOrdered("group") {
			for _, p := range g.Value.GetListOrdered("peer") {
				probe(block.OperatorPath, p.Key, p.Value)
			}
		}
	}
	return diags
}

// captureEnabled reports whether a peer opted into protocol event capture.
// Capture is off unless the peer says otherwise, so an absent container and an
// absent leaf both answer false.
func captureEnabled(capture *config.Tree) bool {
	if capture == nil {
		return false
	}
	enabled, ok := capture.Get("enabled")
	return ok && enabled == configTrue
}

// probeCaptureDirectory creates the directory if absent, then probes it. The
// daemon does exactly this at session start, so the check must too: probing
// without creating would report every first run as broken.
func probeCaptureDirectory(dir string) error {
	if err := os.MkdirAll(dir, captureDirPerm); err != nil {
		return err
	}
	return diagnostic.DoctorProbeWritableDir(dir)
}
