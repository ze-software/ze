// Design: docs/guide/bgp-role.md -- peers that declare no role
// Overview: roleless.go -- rolelessPeers, the one declaration of the set this check reports
// Related: register.go -- the DoctorChecks entry that installs checkRolelessPeers
//
// The check reads the config the doctor runner loaded through the same
// sections the engine delivers to this plugin (config.BuildPluginConfigSections
// over the pruned tree), parsed by the same rolelessPeers the config-load
// warning reads, so `ze doctor` and the warning name one set of peers.

package role

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// doctorPeerNoRoleCode names a peer or a dynamic group that declares no
// RFC 9234 role (internal/core/diagnostic/codes.go).
const doctorPeerNoRoleCode = "doctor-bgp-peer-no-role"

type roleDoctorSubtree struct {
	instance string
	bgp      map[string]any
}

// checkRolelessPeers enumerates the peers and the dynamic groups that declare
// no RFC 9234 role across both the default bgp block and every named network
// instance's bgp block.
func checkRolelessPeers(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	names, err := rolelessPeersFromTree(tree)
	if err != nil {
		return []rpc.DoctorCheckDiagnostic{rolelessDiagnostic(textbuf.New().
			Str("bgp-role: which peers declare no RFC 9234 role is unknown, because the bgp configuration could not be read: ").
			Err(err).Str(". Check the configuration with `ze config validate <config-file>`, then rerun `ze doctor`.").String())}
	}
	if len(names) == 0 {
		return nil
	}
	return []rpc.DoctorCheckDiagnostic{rolelessDiagnostic(textbuf.New().
		Str("peers and dynamic groups declare no RFC 9234 role, so no check a role inserts runs on them: ").
		Join(names, ", ").
		Str(". Add `role { import <role> }` to each peer or group that should carry one, or leave it out deliberately.").String())}
}

// rolelessPeersFromTree names the roleless peers of the config tree, read from
// both the default bgp section and every network/instance/*/bgp section.
//
// It prunes a CLONE: PruneInactive modifies in place, and the doctor runner
// shares one tree across every later check.
func rolelessPeersFromTree(tree *config.Tree) ([]string, error) {
	subtrees, err := roleBGPSubtreesFromTree(tree)
	if err != nil {
		return nil, err
	}
	// refuse-by-default: guards checkRolelessPeers -- an absent bgp section means no peers exist to lack a role
	if len(subtrees) == 0 {
		return nil, nil
	}
	run := detachedRun()
	var names []string
	for _, entry := range subtrees {
		peerNames, err := run.rolelessPeers(entry.bgp)
		if err != nil {
			return nil, err
		}
		prefix := roleSubjectPrefix(entry.instance)
		for _, name := range peerNames {
			names = append(names, prefix+name)
		}
	}
	return names, nil
}

// roleBGPSubtreesFromTree clones tree, prunes inactive nodes, and returns the
// bgp subtrees for the default instance and every named network instance via
// config.BGPBlocks (single walk, default "" first, then sorted by instance).
func roleBGPSubtreesFromTree(tree *config.Tree) ([]roleDoctorSubtree, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, err
	}
	clone := tree.Clone()
	config.PruneInactive(clone, schema)

	blocks := config.BGPBlocks(clone)
	subtrees := make([]roleDoctorSubtree, 0, len(blocks))
	for _, block := range blocks {
		if block.Tree == nil {
			continue
		}
		subtrees = append(subtrees, roleDoctorSubtree{
			instance: block.Instance,
			bgp:      block.Tree.ToPluginMap(),
		})
	}
	return subtrees, nil
}

// checkRoleConfigUnapplied reports role configuration issues that prevent
// bgp-role from applying the Role capability and OTC leak protection on a peer
// (AC-60: no usable static remote IP; AC-66: invalid role value or unrecognized
// / non-string export token) across the default and named network instances.
func checkRoleConfigUnapplied(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards registry.DoctorCheckDef -- no config tree supplied to this post-config check means no BGP role config to inspect
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	subtrees, err := roleBGPSubtreesFromTree(tree)
	if err != nil {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPRoleConfigUnapplied,
			Severity: string(diagnostic.SeverityError),
			Message: textbuf.New().
				Str("bgp-role: role configuration could not be verified because the bgp section could not be read: ").
				Err(err).Str(".").String(),
			Fix: fixConfigValidate,
		}}
	}
	// refuse-by-default: guards registry.DoctorCheckDef -- an absent or fully inactive bgp section has no role config to check
	if len(subtrees) == 0 {
		return nil
	}
	run := detachedRun()
	var diags []rpc.DoctorCheckDiagnostic
	for _, entry := range subtrees {
		issues := run.collectRoleConfigIssuesInInstance(entry.instance, entry.bgp)
		for _, issue := range issues {
			diags = append(diags, rpc.DoctorCheckDiagnostic{
				Code:     codeDoctorBGPRoleConfigUnapplied,
				Severity: string(diagnostic.SeverityError),
				Message:  issue.message,
				Fix:      issue.fix,
			})
		}
	}
	return diags
}

// rolelessDiagnostic is a warning under doctorPeerNoRoleCode.
func rolelessDiagnostic(message string) rpc.DoctorCheckDiagnostic {
	return rpc.DoctorCheckDiagnostic{
		Code:     doctorPeerNoRoleCode,
		Severity: string(diagnostic.SeverityWarning),
		Message:  message,
		Fix:      "set bgp peer <peer> role import <role>",
	}
}
