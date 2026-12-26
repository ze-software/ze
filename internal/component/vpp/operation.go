// Design: docs/architecture/config/apply-ordering.md -- VPP startup reload ordering before interface operations
// Related: register.go -- plugin registration and operation callbacks
// Related: startup_lifecycle.go -- vppLifecycle.Install and newVPPConfigTx
// Related: startup_requirements.go -- startsSameVPP

package vpp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// operationApplyVPPStartup applies a VPP startup change (such as loading
// gre_plugin.so or vxlan_plugin.so on the first GRE/VXLAN tunnel commit)
// before interface operations and Zone 3 consumers call those binary APIs.
const operationApplyVPPStartup sdk.ConfigOperationType = "apply-vpp-startup"

const configRootInterface = "interface"

// vppInterfaceOperations lists the interface root's operation labels that talk
// to the VPP dataplane and must wait when VPP restarts to load a startup plugin.
var vppInterfaceOperations = []sdk.ConfigOperationType{
	"add-interface",
	"remove-interface",
	"add-address",
	"remove-address",
	"place-interfaces",
	"add-instance-address",
	"remove-instance-address",
	"return-address",
	"configure-interfaces",
}

var errVPPOperationUnsupported = errors.New("vpp: plugin does not support this config operation")

func registerVPPOperations() error {
	if err := tx.RegisterOperationDecomposer(componentVPP, decomposeVPPOperations, configRootInterface); err != nil {
		return err
	}
	for _, after := range vppInterfaceOperations {
		if err := tx.RegisterConstraintRule(tx.ConstraintRule{
			ID:       "vpp-startup-before-" + string(after),
			Before:   tx.OperationSelector{Type: operationApplyVPPStartup},
			After:    tx.OperationSelector{Type: after},
			Relation: tx.ResourceRelationAny,
		}); err != nil {
			return err
		}
	}
	return nil
}

// vppOperationDecls declares operationApplyVPPStartup without Decompose: the
// in-process decomposer above emits it only when a running VPP needs a restart
// (startsSameVPP is false), leaving ordinary commits on the coarse section path.
func vppOperationDecls() []sdk.ConfigOperationDecl {
	return []sdk.ConfigOperationDecl{{
		Root:       componentVPP,
		Operations: []sdk.ConfigOperationType{operationApplyVPPStartup},
	}}
}

// decomposeVPPOperations emits operationApplyVPPStartup when both the running
// and candidate configurations have VPP enabled and their VPP startup output
// differs (for example, adding the first GRE or VXLAN tunnel under interface
// backend vpp requires restarting VPP with gre_plugin.so or vxlan_plugin.so
// before configure-interfaces calls those binary APIs).
//
// When VPP is absent or disabled on either side, or startsSameVPP holds, it
// returns nil so kernel-only commits, auto-loaded VPP commits, VPP removal
// commits, and ordinary interface edits stay unchanged.
func decomposeVPPOperations(_ context.Context, req tx.DecomposeRequest) ([]tx.ConfigOperation, error) {
	if req.Root != componentVPP {
		return nil, nil
	}
	hasActive, err := hasRootJSON(req.ActiveRoot)
	if err != nil {
		return nil, fmt.Errorf("vpp operation decompose active: %w", err)
	}
	if !hasActive {
		return nil, nil
	}
	hasCandidate, err := hasRootJSON(req.CandidateRoot)
	if err != nil {
		return nil, fmt.Errorf("vpp operation decompose candidate: %w", err)
	}
	if !hasCandidate {
		return nil, nil
	}
	ifaceSides := req.Further[configRootInterface]
	active, err := parseVPPForDecompose(req.ActiveRoot, ifaceSides.Active)
	if err != nil {
		return nil, fmt.Errorf("vpp operation decompose active: %w", err)
	}
	candidate, err := parseVPPForDecompose(req.CandidateRoot, ifaceSides.Candidate)
	if err != nil {
		return nil, fmt.Errorf("vpp operation decompose candidate: %w", err)
	}
	if !active.Enabled {
		return nil, nil
	}
	if !candidate.Enabled {
		return nil, nil
	}
	if startsSameVPP(active, candidate) {
		return nil, nil
	}
	return []tx.ConfigOperation{{
		ID:    "vpp-apply-startup",
		Root:  componentVPP,
		Owner: componentVPP,
		Type:  operationApplyVPPStartup,
		Verb:  tx.VerbModify,
	}}, nil
}

func hasRootJSON(raw string) (bool, error) {
	if raw == "" {
		return false, nil
	}
	if raw == "{}" {
		return false, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return false, err
	}
	return len(m) > 0, nil
}

func parseVPPForDecompose(vppJSON, ifaceJSON string) (*VPPSettings, error) {
	sections := []sdk.ConfigSection{{Root: componentVPP, Data: vppJSON}}
	hasIface, err := hasRootJSON(ifaceJSON)
	if err != nil {
		return nil, err
	}
	if hasIface {
		sections = append(sections, sdk.ConfigSection{Root: configRootInterface, Data: ifaceJSON})
	}
	return ParseConfigSections(sections)
}

func registerVPPOperationCallbacks(p *sdk.Plugin, cfgTx *sdk.ConfigTx[*VPPSettings]) {
	p.OnConfigOperationVerify(func(input sdk.ConfigOperationVerifyInput) error { //nolint:gocritic // hugeParam: the SDK callback fixes the value signature.
		if input.Operation.Type != operationApplyVPPStartup {
			return fmt.Errorf("%w: %s", errVPPOperationUnsupported, input.Operation.Type)
		}
		return nil
	})
	p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) { //nolint:gocritic // hugeParam: the SDK callback fixes the value signature.
		if input.Operation.Type != operationApplyVPPStartup {
			return nil, fmt.Errorf("%w: %s", errVPPOperationUnsupported, input.Operation.Type)
		}
		if err := cfgTx.Apply(); err != nil {
			return nil, err
		}
		return &sdk.ConfigOperationApplyOutput{Status: "ok"}, nil
	})
	p.OnConfigOperationRollback(func(_ sdk.ConfigOperationRollbackInput) error {
		return cfgTx.Rollback()
	})
	p.OnConfigOperationCommit(func(_ sdk.ConfigOperationCommitInput) error {
		return nil
	})
}
