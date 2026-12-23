// Design: docs/architecture/iface/management.md -- what the doctor and the metric compare the kernel with
// Related: resolve.go -- setResolverConfig, the one writer of runningConfig
// Related: doctor_instance.go -- the check that reads it
// Related: instance_metric.go -- the gauge that reads it

package iface

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// runningConfig is the config this process applied last, for a reader outside the engine
// of this component. An apply that fails puts the one before it back. It is nil until the
// first apply. A reader MUST NOT change what it points to.
var runningConfig atomic.Pointer[ifaceConfig]

// policyInterface is one interface that a policy route names. Name holds the text of the
// config, which ends in '*' when it is the start of several names.
type policyInterface struct {
	Policy string
	Name   string
}

// matches reports whether the policy route names the interface.
func (p *policyInterface) matches(name string) bool {
	if start, isPattern := strings.CutSuffix(p.Name, "*"); isPattern {
		return strings.HasPrefix(name, start)
	}
	return name == p.Name
}

// policyInterfaces answers each interface that a policy route of the delivered policy
// section names, sorted by policy. A delivery with no such section names none.
func policyInterfaces(sections []sdk.ConfigSection) ([]policyInterface, error) {
	var named []policyInterface
	for i := range sections {
		if sections[i].Root != configRootPolicy {
			continue
		}
		if strings.TrimSpace(sections[i].Data) == "" {
			continue
		}
		var root map[string]any
		if err := json.Unmarshal([]byte(sections[i].Data), &root); err != nil {
			return nil, fmt.Errorf("policy: %w", err)
		}
		routes := configvalue.Section(configRootPolicy+"/route", root)
		for _, policy := range slices.Sorted(maps.Keys(routes)) {
			route, isMap := routes[policy].(map[string]any)
			if !isMap {
				continue // The policy-routes plugin refuses it.
			}
			for _, name := range configvalue.LeafList(route["interface"]) {
				named = append(named, policyInterface{Policy: policy, Name: name})
			}
		}
	}
	return named, nil
}
