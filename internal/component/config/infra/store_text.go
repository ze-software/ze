// Design: docs/architecture/appliance/device-config.md -- the check of a pushed file
// Related: bgp.go -- the seams the BGP engine answers through

package infra

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
)

// ReadConfigToStore is config.ReadConfig for a text that a start runs and then
// makes the active version, such as a pushed file. Ze runs with a fault only when it
// has nothing better to run: a start with the stored configuration leaves down a
// peer, a listener or a service it cannot run, and serves. Beside a pushed file there
// is a stored configuration, and a commit refuses a text with such a fault, so every
// later commit that keeps the text would be refused. This therefore also refuses what
// the checks of `ze config validate` refuse beside the load: a listener conflict, what
// the in-process plugin verifiers refuse, a BGP peer that is refused or incomplete,
// and a listener that Ze would not open as written.
//
// It publishes nothing and starts nothing. It does not refuse a REST, gRPC or MCP
// listener for a credential that is not in the text: the users and secrets of the
// daemon are not known when a file is judged. Such a listener stays down and is
// reported.
func ReadConfigToStore(input, configPath string, cliPlugins []string) (*config.LoadConfigResult, error) {
	res, err := config.ReadConfig(input, configPath, cliPlugins)
	if err != nil {
		return nil, err
	}
	if err := config.RefuseListenerConflict(res.Tree); err != nil {
		return nil, err
	}
	if err := config.JoinPluginConfigVerifyErrors(config.VerifyPluginConfig(res.Tree)); err != nil {
		return nil, err
	}
	if err := refuseBGPPeers(res.Tree); err != nil {
		return nil, err
	}
	if err := refuseOpenListeners(res.Tree); err != nil {
		return nil, err
	}
	return res, nil
}

// refuseOpenListeners refuses an MCP, gNMI or looking glass listener that Ze would
// not open as the configuration writes it, such as one off loopback that takes a
// password without TLS. An MCP listener with no credential is not refused here: the
// secret can come from --mcp-secret, which this check cannot see.
func refuseOpenListeners(tree *config.Tree) error {
	target := config.DetachedValidationContext()
	if mcp, ok := config.ExtractMCPConfig(tree); ok {
		if !mcp.ForTarget(target).LacksCredential() {
			if err := firstError(config.ValidateMCP(tree, target)); err != nil {
				return err
			}
		}
	}
	// The environment of this Ze can name the certificate, the secret and the
	// addresses, and the start and a commit both read it.
	if gnmi, ok := config.ResolveGNMIConfig(tree); ok {
		if refusals := gnmi.Refusals(); len(refusals) > 0 {
			return refusals[0]
		}
	}
	if err := firstError(config.ValidateLGEndpoints(tree, target, true)); err != nil {
		return err
	}
	return refuseLGCertificate(tree)
}

// refuseLGCertificate refuses a looking glass whose named certificate cannot be
// presented. ValidateLGEndpoints asks this only of a looking glass with a login.
func refuseLGCertificate(tree *config.Tree) error {
	lg, err := config.ResolveEffectiveLG(tree)
	if err != nil {
		return err
	}
	if !lg.Active {
		return nil
	}
	if err := config.CheckLGCandidateCertificate(tree, lg.Certificate); err != nil {
		return opererr.Wrap(err, "the looking glass cannot present the certificate "+lg.Certificate,
			"Ze would leave it down, and refuses a commit of this configuration",
			"correct pki certificate "+lg.Certificate+", or delete environment looking-glass certificate")
	}
	return nil
}

// firstError answers the first finding that is an error as the operator error it
// states, and nil when each one is a warning or a notice. A finding can state no
// reason or no fix, which opererr.New takes for a defect, so each has a general one.
func firstError(findings []diagnostic.Diagnostic) error {
	for i := range findings {
		finding := &findings[i]
		if finding.Severity != diagnostic.SeverityError {
			continue
		}
		why, fix := finding.Help, finding.Fix
		if why == "" {
			why = "Ze does not open a listener with this setting, and refuses a commit of it"
		}
		if fix == "" {
			fix = "correct the setting this message names"
		}
		return opererr.New(finding.Message, why, fix)
	}
	return nil
}

// refuseBGPPeers refuses what a commit refuses of the BGP peers of tree. The peer
// validator only logs a peer that lacks a setting, so the summary, which names the
// settings whose absence fails a commit, is asked too.
func refuseBGPPeers(tree *config.Tree) error {
	if !config.HasAnyBGPBlock(tree) {
		return nil
	}
	if tree.GetContainer("bgp") != nil {
		if err := ValidateBGPPeers(tree); err != nil {
			return err
		}
	}
	peers, err := SummarizeBGPPeers(tree)
	if err != nil {
		return err
	}
	if len(peers.Refused) == 0 {
		return nil
	}
	first := peers.Refused[0]
	return opererr.New(first.Peer+" has no "+first.Setting,
		"its session cannot start, and Ze refuses a commit of this configuration", first.Fix)
}
