// Design: docs/architecture/appliance/device-config.md -- the check of a pushed file
// Related: bgp.go -- the seams the BGP engine answers through

package infra

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

// ReadConfigToStore is config.ReadConfig for a text that a start runs and then
// makes the active version, such as a pushed file. A start is tolerant: it leaves
// down a peer, a listener or a service it cannot run, and serves. A commit refuses
// the same text, so a text that a start only tolerates would make Ze refuse every
// later commit that keeps it. This therefore also refuses what the checks of `ze
// config validate` refuse beside the load: a listener conflict, what the in-process
// plugin verifiers refuse, and a BGP peer that is refused or incomplete.
//
// It publishes nothing and starts nothing. It does not ask for the credential of an
// API listener: the users and secrets of the daemon are not known when a file is
// judged, and such a listener stays down and is reported.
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
	return res, nil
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
