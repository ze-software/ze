// Design: docs/architecture/provisioning/dhcp-server.md -- an enabled DHCP server names its interfaces
// Related: config.go -- parseConfig and verifyConfig, the refusals the tree validator answers
// Related: config_tx.go -- parseDHCPSections, which the tree validator and the transaction both run

package dhcpserver

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
)

// errNoListenInterface is the refusal of an enabled DHCP server that names no
// listen-interface.
func errNoListenInterface() error {
	return opererr.New(
		"service dhcp-server is enabled and names no listen-interface",
		"the DHCP server opens one socket for each interface named, so with none it serves nobody. "+
			"Several interfaces can be named: run the command once for each",
		"set service dhcp-server listen-interface <interface>",
	)
}

// validateDHCPServerTree answers every refusal of parseDHCPSections, for
// `ze config validate`, a commit, a reload and a start. It is registered as a
// scoped tree validator because a start runs it before any plugin: the start
// leaves out this one block and the daemon runs, where a refusal from the
// plugin's Stage 2 configure stops the daemon.
//
// It is the only place that reports them. The static verifier
// (verifyDHCPConfig) runs beside it in a validate and a commit, and would
// print each one a second time. The block goes through the section the engine
// delivers, so both read the same values with the same parser.
func validateDHCPServerTree(tree *config.Tree) error {
	if tree == nil {
		return nil
	}
	if tree.GetContainerPath(dhcpServiceBlock) == nil {
		return nil
	}
	sections, err := config.BuildPluginConfigSections(tree.ToPluginMap(), []string{configRootService})
	if err != nil {
		return fmt.Errorf("service dhcp-server: build the config section: %w", err)
	}
	if _, _, err := parseDHCPSections(sections); err != nil {
		return &config.CodedError{Code: diagnostic.CodeConfigPluginVerify, Err: err}
	}
	return nil
}
