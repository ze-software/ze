// Design: docs/architecture/config/apply-ordering.md -- the operation that applies the settings before a network instance
// Related: register.go -- the plugin that registers the decomposer
// Related: config_apply.go -- configApplier, which applies the operation

package sysctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	operationApplySettings     sdk.ConfigOperationType = sysctlevents.OperationApplySettings
	operationApplySettingsLast sdk.ConfigOperationType = sysctlevents.OperationApplySettingsLast
)

// interfaceOperations are the operations of the interface component that end with the socket
// values of the network instances, forward or in their undo. The names are those of
// internal/component/iface; a plan that holds none of them has no such order.
var interfaceOperations = []sdk.ConfigOperationType{"place-interfaces", "configure-interfaces"}

// registerLastOperationRules puts operationApplySettingsLast after each of them. The undo of a
// commit runs the other way round, so the settings let go of the socket keys before the
// interface component takes them again. The order of operationApplySettings is a rule of the
// interface component, which reads the values back.
func registerLastOperationRules() error {
	for _, before := range interfaceOperations {
		if err := tx.RegisterConstraintRule(tx.ConstraintRule{
			ID:       "sysctl-" + string(before) + "-before-last-settings",
			Before:   tx.OperationSelector{Type: before},
			After:    tx.OperationSelector{Type: operationApplySettingsLast},
			Relation: tx.ResourceRelationAny,
		}); err != nil {
			return err
		}
	}
	return nil
}

// appliesSettings reports whether operation applies the `sysctl` root.
func appliesSettings(operation sdk.ConfigOperationType) bool {
	return operation == operationApplySettings || operation == operationApplySettingsLast
}

var errSysctlOperation = errors.New("sysctl: the plugin does not support this config operation")

// instanceSocketSuffix ends the kernel keys that let a socket of the default network instance
// receive the packets of every other one: net.ipv4.raw_l3mdev_accept, and those of TCP and UDP.
const instanceSocketSuffix = "_l3mdev_accept"

// decomposeSysctl answers one operation that applies the whole `sysctl` root, when the commit
// changes one of the socket settings above and a side of the commit has a named network
// instance. The interface component sets those keys for the instances and reads them back in
// the same commit. A setting that this commit removes has to let go of its key before that,
// and a section apply runs too late. When only the running config has an instance, the
// interface component lets go of the keys, so the settings are applied after it.
//
// In every other commit it answers nothing, and the root is applied as a section, after the
// interfaces are there. A setting for an interface that a commit with the operation creates
// waits for that interface (waiting.go).
func decomposeSysctl(_ context.Context, req tx.DecomposeRequest) ([]tx.ConfigOperation, error) {
	if req.Root != configRoot {
		return nil, nil
	}
	changed, err := diffHasKeys(req.Diff)
	if err != nil {
		return nil, fmt.Errorf("sysctl operation decompose diff: %w", err)
	}
	if !changed {
		return nil, nil
	}
	network := req.Further[networkinstance.ConfigRoot]
	operation := operationApplySettings
	named, err := hasNamedInstance(network.Candidate)
	if err != nil {
		return nil, err
	}
	if !named {
		operation = operationApplySettingsLast
		named, err = hasNamedInstance(network.Active)
	}
	if err != nil {
		return nil, err
	}
	if !named {
		return nil, nil
	}
	changed, err = instanceSocketsChanged(req.ActiveRoot, req.CandidateRoot)
	if err != nil {
		return nil, fmt.Errorf("sysctl operation decompose settings: %w", err)
	}
	if !changed {
		return nil, nil
	}
	return []tx.ConfigOperation{{
		ID:    "sysctl-apply-settings",
		Root:  configRoot,
		Owner: configRoot,
		Type:  operation,
		Verb:  tx.VerbModify,
		Params: tx.ConfigOperationParams{
			Config: json.RawMessage(req.CandidateRoot),
		},
	}}, nil
}

// hasNamedInstance reports whether a side of the `network` root has a named network instance.
func hasNamedInstance(network string) (bool, error) {
	if network == "" {
		return false, nil
	}
	instances, err := networkinstance.ParseConfig(network)
	if err != nil {
		return false, fmt.Errorf("sysctl operation decompose network instances: %w", err)
	}
	return len(instances.Named()) > 0, nil
}

// instanceSocketsChanged reports whether the two sides of the `sysctl` root differ in a socket
// setting. It does not read the diff: a diff can name the setting, its value, or the whole root.
func instanceSocketsChanged(active, candidate string) (bool, error) {
	before, err := instanceSocketSettings(active)
	if err != nil {
		return false, err
	}
	after, err := instanceSocketSettings(candidate)
	if err != nil {
		return false, err
	}
	return !maps.Equal(before, after), nil
}

func instanceSocketSettings(root string) (map[string]string, error) {
	if !json.Valid([]byte(root)) {
		return nil, errSysctlConfigJSON
	}
	settings := parseSysctlConfig(root)
	maps.DeleteFunc(settings, func(key, _ string) bool { return !strings.HasSuffix(key, instanceSocketSuffix) })
	return settings, nil
}

func diffHasKeys(diff tx.DiffSection) (bool, error) {
	for _, raw := range []string{diff.Added, diff.Removed, diff.Changed} {
		if raw == "" {
			continue
		}
		var entries map[string]any
		if err := json.Unmarshal([]byte(raw), &entries); err != nil {
			return false, err
		}
		if len(entries) > 0 {
			return true, nil
		}
	}
	return false, nil
}

// sysctlOperationDecls does not set Decompose: the engine asks the decomposer above when
// `sysctl` changes, and the plugin takes no part in a commit that leaves it alone.
func sysctlOperationDecls() []sdk.ConfigOperationDecl {
	return []sdk.ConfigOperationDecl{{
		Root:       configRoot,
		Operations: []sdk.ConfigOperationType{operationApplySettings, operationApplySettingsLast},
	}}
}
