// Design: docs/architecture/provisioning/tftp-server.md -- an enabled TFTP server names its interfaces
// Related: config.go -- verifyConfig, the refusals the tree validator answers
// Related: config_tx.go -- readTFTPSections, the static verifier, which leaves those refusals to it

package tftpserver

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
)

// errNoListenInterface is the refusal of an enabled TFTP server that names no
// listen-interface.
func errNoListenInterface() error {
	return opererr.New(
		"service tftp-server is enabled and names no listen-interface",
		"the TFTP server opens one socket for each interface named, so with none it serves nobody. "+
			"Several interfaces can be named: run the command once for each",
		"set service tftp-server listen-interface <interface>",
	)
}

// validateTFTPServerTree answers every refusal of verifyConfig, for
// `ze config validate`, a commit, a reload and a start. It is registered as a
// scoped tree validator because a start runs it before any plugin: the start
// leaves out this one block and the daemon runs, where a refusal from the
// plugin's Stage 2 configure stops the daemon.
//
// It is the only place that reports them. The static verifier
// (verifyTFTPConfig) runs beside it in a validate and a commit, and would
// print each one a second time. The block goes through the sections the engine
// delivers and the plugin's own reader, so the validator and the plugin judge
// the same values: a leaf the reader drops, such as an empty listen-interface,
// is dropped here too.
//
// An error of that reader is not answered here, because each one is already
// reported: the parse refuses a number outside its YANG range, and the
// reference walk leaves the block out for a bad access list
// (TestStartLeavesOutTFTPServerWithBadAccessList).
func validateTFTPServerTree(tree *config.Tree) error {
	if tree == nil {
		return nil
	}
	if tree.GetContainerPath(tftpServiceBlock) == nil {
		return nil
	}
	sections, err := config.BuildPluginConfigSections(tree.ToPluginMap(), []string{configRootService, policy.RootName})
	if err != nil {
		return fmt.Errorf("service tftp-server: build the config sections: %w", err)
	}
	cfg, _, readErr := readTFTPSections(sections)
	// refuse-by-default: guards config.RegisterScopedTreeValidator -- the parse refuses a number outside its YANG range, and the reference walk leaves the block out for a bad access list, so answering readErr here would report it twice
	if readErr != nil {
		return nil //nolint:nilerr // the parse and the reference walk report what readErr holds
	}
	if err := verifyConfig(cfg); err != nil {
		return &config.CodedError{Code: diagnostic.CodeConfigPluginVerify, Err: err}
	}
	return nil
}
