// Design: docs/guide/redistribution.md -- the OSPF export chain over redistributed routes
// Related: redistribute/export.go -- Consumer.SetExportChain and the consumer's judgment
// Related: config_transaction.go -- parses the chain with the runtime config for sdk.ConfigTx.
// Related: vrf_runtime.go -- installs and restores per-instance chains through sdk.ConfigTx.

package ospf

import (
	"encoding/json"
	"fmt"

	"github.com/ze-software/ze/internal/component/policy"
	ospfredistribute "github.com/ze-software/ze/internal/plugins/ospf/redistribute"
)

// exportAttachment is the filter attachment of `ospf filter export`.
const exportAttachment = "ospf export"

// exportChainConfig is the compiled `ospf filter export` chain of one config.
// A nil chain means the config sets no export chain.
type exportChainConfig struct {
	chain *policy.RouteChain
}

// installOn makes c the chain consumer judges redistributed routes with. A nil
// consumer is a no-op (for example, during Stage 2 configure before OnStarted
// creates the redistribution consumer).
func (c exportChainConfig) installOn(consumer *ospfredistribute.Consumer) {
	if consumer == nil {
		return
	}
	if c.chain == nil {
		consumer.SetExportChain(nil)
		return
	}
	consumer.SetExportChain(c.chain)
}

// extractPolicyConfig decodes the delivered policy root map, or returns nil
// when no policy section is present.
func extractPolicyConfig(sections []configSection) (map[string]any, error) {
	var policyCfg map[string]any
	for _, s := range sections {
		if s.Root != policy.RootName {
			continue
		}
		if s.Data == "" {
			continue
		}
		var wrapper map[string]any
		if err := json.Unmarshal([]byte(s.Data), &wrapper); err != nil {
			return nil, fmt.Errorf("ospf: the delivered %s section is not a JSON object: %w", s.Root, err)
		}
		tree, _ := wrapper[s.Root].(map[string]any)
		policyCfg = tree
	}
	return policyCfg, nil
}

// parseExportChainForBlock compiles the export chain of one unwrapped OSPF
// block (whose operator config path is rootPath) against policyCfg.
func parseExportChainForBlock(rootPath string, ospfCfg, policyCfg map[string]any) (exportChainConfig, error) {
	if rootPath == "" {
		rootPath = Namespace
	}
	chain, present, err := policy.CompileExportChain(rootPath, exportAttachment, ospfCfg, policyCfg)
	if err != nil {
		return exportChainConfig{}, err
	}
	if !present {
		return exportChainConfig{}, nil
	}
	return exportChainConfig{chain: chain}, nil
}

// parseExportChain compiles the export chain from the ospf section against the
// filter instances of the policy section. A config with no ospf section, or no
// export container, compiles to no chain.
func parseExportChain(sections []configSection) (exportChainConfig, error) {
	policyCfg, err := extractPolicyConfig(sections)
	if err != nil {
		return exportChainConfig{}, err
	}
	var ospfCfg map[string]any
	for _, s := range sections {
		if s.Root != Namespace {
			continue
		}
		if s.Data == "" {
			continue
		}
		var wrapper map[string]any
		if err := json.Unmarshal([]byte(s.Data), &wrapper); err != nil {
			return exportChainConfig{}, fmt.Errorf("ospf: the delivered %s section is not a JSON object: %w", s.Root, err)
		}
		// An absent or empty root holds no export chain and no filter instance.
		tree, _ := wrapper[s.Root].(map[string]any)
		ospfCfg = tree
	}
	return parseExportChainForBlock(Namespace, ospfCfg, policyCfg)
}
