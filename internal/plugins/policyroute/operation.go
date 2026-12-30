// Design: docs/architecture/policyroute/policy-routing.md -- the two operations of a commit that moves an interface
// Related: hold_state.go -- hold and release, which hold-policy applies and undoes
// Related: installer.go -- apply and undo, which install-policy applies and undoes
// Related: placement.go -- readInstances, which says where a configuration puts an interface

package policyroute

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/networkinstance"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// The operations of a commit that moves an interface of a policy between network instances.
// The plan of any other commit has none of them, and policy routing then applies its
// section in one step.
const (
	operationHoldPolicy    sdk.ConfigOperationType = "hold-policy"
	operationInstallPolicy sdk.ConfigOperationType = "install-policy"
)

// steeringKind is the resource of both operations. The planner knows no such kind, so it
// orders them as it orders a program that binds an address: what destroys the resource runs
// before any address goes or interface moves, and what changes it runs once every address and
// interface is in place. No rule has to name an operation of the interface component.
const steeringKind tx.ResourceKind = "policy-steering"

// operationFurtherRoots are the roots the decomposer plans from beside its own. A commit that
// changes one of them alone can move an interface of a policy too.
var operationFurtherRoots = []string{configRootPolicy, configRootInterface, networkinstance.ConfigRoot}

// policyOperationDecls does not set Decompose: the engine asks the registered decomposer, and
// the plugin takes part in every commit of its roots because it reads them.
func policyOperationDecls() []sdk.ConfigOperationDecl {
	return []sdk.ConfigOperationDecl{{
		Root:       configRoot,
		Operations: []sdk.ConfigOperationType{operationHoldPolicy, operationInstallPolicy},
	}}
}

// holdRequest is the Spec of a hold-policy operation.
type holdRequest struct {
	Interfaces movingInterfaces `json:"interfaces"`
}

// changingInterface is an interface of a commit as its two sides describe it. Devices holds
// the kernel names they give it. AnyDevice says that one of them selects the device with
// `mac match`, so the kernel alone knows it.
type changingInterface struct {
	Name      string
	Devices   []string
	AnyDevice bool
}

// holds answers the interface once for each of its devices.
func (c changingInterface) holds() []heldInterface {
	if len(c.Devices) == 0 {
		return []heldInterface{{Name: c.Name}}
	}
	holds := make([]heldInterface, 0, len(c.Devices))
	for _, device := range c.Devices {
		holds = append(holds, heldInterface{Name: c.Name, Device: device})
	}
	return holds
}

// steered reports whether a policy of wanted can steer packets of the interface, or reaches a
// next hop over it. With AnyDevice every policy can: the hold then drops what matches the
// device the interface has at that moment, which can be nothing.
func (c changingInterface) steered(wanted []wantedPlace) bool {
	if c.AnyDevice {
		return len(wanted) > 0
	}
	return slices.ContainsFunc(c.holds(), func(h heldInterface) bool { _, ok := wantedAt(wanted, h); return ok })
}

// deviceOf answers the kernel name that selectors give the interface name, and false when a
// hardware address selects its device, which wins over os-name (iface.ResolveDevice). The
// device of a VLAN unit <parent>.<vlan-id> is that of its parent with the same end.
func deviceOf(selectors map[string]deviceSelector, name string) (device string, known bool) {
	selector := selectorOf(selectors, name)
	if selector.MatchMAC != "" {
		return "", false
	}
	if selector.OSName == "" {
		return name, true
	}
	if _, own := selectors[name]; own {
		return selector.OSName, true
	}
	return selector.OSName + name[strings.LastIndexByte(name, '.'):], true
}

// decomposePolicyOperations answers hold-policy and install-policy when the commit moves an
// interface that a policy of either configuration steers, or reaches a next hop over. The two
// carry the whole change of policy routing. In every other commit it answers nothing.
//
// The answer depends on the two sides alone, never on the kernel or the running selectors, so
// both passes of the planner get the same one.
func decomposePolicyOperations(_ context.Context, req tx.DecomposeRequest) ([]tx.ConfigOperation, error) {
	if req.Root != configRoot {
		return nil, nil
	}
	active := operationSections(req.ActiveRoot, req.Further, func(sides tx.RootSides) string { return sides.Active })
	candidate := operationSections(req.CandidateRoot, req.Further, func(sides tx.RootSides) string { return sides.Candidate })
	changing, err := changingInterfaces(active, candidate)
	if err != nil {
		return nil, fmt.Errorf("policy operation decompose: %w", err)
	}
	if len(changing) == 0 {
		return nil, nil
	}
	var wanted []wantedPlace
	for _, sections := range [][]sdk.ConfigSection{active, candidate} {
		policies, err := parsePolicySections(sections)
		if err != nil {
			return nil, fmt.Errorf("policy operation decompose: %w", err)
		}
		layout, err := readInstances(sections)
		if err != nil {
			return nil, fmt.Errorf("policy operation decompose: %w", err)
		}
		wanted = append(wanted, wantedPlaces(policies, layout.tables)...)
	}
	var held []heldInterface
	for _, c := range changing {
		if c.steered(wanted) {
			held = append(held, c.holds()...)
		}
	}
	if len(held) == 0 {
		return nil, nil
	}
	spec, err := json.Marshal(holdRequest{Interfaces: movingOf(held)})
	if err != nil {
		return nil, fmt.Errorf("policy operation decompose: %w", err)
	}
	steering := tx.ResourceRef{Kind: steeringKind, Name: pluginName}
	return []tx.ConfigOperation{
		{
			ID:       pluginName + "-hold",
			Root:     configRoot,
			Owner:    pluginName,
			Type:     operationHoldPolicy,
			Verb:     tx.VerbDestroy,
			Target:   steering,
			Produces: []tx.ResourceRef{steering},
			Params:   tx.ConfigOperationParams{Spec: spec},
		},
		{
			ID:       pluginName + "-install",
			Root:     configRoot,
			Owner:    pluginName,
			Type:     operationInstallPolicy,
			Verb:     tx.VerbModify,
			Target:   steering,
			Consumes: []tx.ResourceRef{steering},
		},
	}, nil
}

// operationSections answers one side of a request in the form of a delivery. A root that side
// does not hold is left out, as a delivery leaves it out.
func operationSections(own string, further map[string]tx.RootSides, side func(tx.RootSides) string) []sdk.ConfigSection {
	sections := []sdk.ConfigSection{{Root: configRoot, Data: own}}
	for _, root := range operationFurtherRoots {
		data := side(further[root])
		if data == "" {
			continue
		}
		if data == "{}" {
			continue
		}
		sections = append(sections, sdk.ConfigSection{Root: root, Data: data})
	}
	return sections
}

// changingInterfaces lists the interfaces that change between two configurations, sorted by
// the name the configuration gives them, with the devices of both.
func changingInterfaces(active, candidate []sdk.ConfigSection) ([]changingInterface, error) {
	names, oldSelectors, newSelectors, err := changingNames(active, candidate)
	if err != nil {
		return nil, err
	}
	changing := make([]changingInterface, 0, len(names))
	for _, name := range names {
		c := changingInterface{Name: name}
		for _, selectors := range []map[string]deviceSelector{oldSelectors, newSelectors} {
			device, known := deviceOf(selectors, name)
			if !known {
				c.AnyDevice = true
				continue
			}
			if !slices.Contains(c.Devices, device) {
				c.Devices = append(c.Devices, device)
			}
		}
		changing = append(changing, c)
	}
	return changing, nil
}

// changingNames lists the interfaces whose network instance, or the table of it, differs
// between two configurations, and answers the selectors of both. A member that stays in its
// instance but selects another device is one of them, because its device leaves.
func changingNames(active, candidate []sdk.ConfigSection) (names []string, oldSelectors, newSelectors map[string]deviceSelector, err error) {
	before, err := readInstances(active)
	if err != nil {
		return nil, nil, nil, err
	}
	after, err := readInstances(candidate)
	if err != nil {
		return nil, nil, nil, err
	}
	members := make([]string, 0, len(before.members)+len(after.members))
	for name := range before.members {
		members = append(members, name)
	}
	for name := range after.members {
		members = append(members, name)
	}
	if len(members) == 0 {
		return nil, nil, nil, nil
	}
	slices.Sort(members)
	if oldSelectors, err = deviceSelectors(active); err != nil {
		return nil, nil, nil, err
	}
	if newSelectors, err = deviceSelectors(candidate); err != nil {
		return nil, nil, nil, err
	}
	names = slices.DeleteFunc(slices.Compact(members), func(name string) bool {
		if before.placeOf(name) != after.placeOf(name) {
			return false
		}
		return selectorOf(oldSelectors, name) == selectorOf(newSelectors, name)
	})
	return names, oldSelectors, newSelectors, nil
}

// placeOf answers where the configuration puts the interface name.
func (l instanceLayout) placeOf(name string) place {
	instance := l.members[name] // Empty for the default instance, which has no table here.
	return place{Instance: instance, Table: l.tables[instance]}
}

// deviceSelector is what makes an interface take a device of another name.
type deviceSelector struct {
	OSName   string
	MatchMAC string
}

// deviceSelectors reads the selector of each interface of a delivery that has one.
func deviceSelectors(sections []sdk.ConfigSection) (map[string]deviceSelector, error) {
	selectors := make(map[string]deviceSelector)
	for _, section := range sections {
		if section.Root != configRootInterface {
			continue
		}
		var root map[string]any
		if err := json.Unmarshal([]byte(section.Data), &root); err != nil {
			return nil, fmt.Errorf("decode interface: %w", err)
		}
		for _, kind := range configvalue.Section(configRootInterface, root) {
			entries, ok := kind.(map[string]any)
			if !ok {
				continue // A leaf of the section, such as backend.
			}
			for name, value := range entries {
				entry, ok := value.(map[string]any)
				if !ok {
					continue
				}
				if selector := readSelector(name, entry); selector != (deviceSelector{}) {
					selectors[name] = selector
				}
			}
		}
	}
	return selectors, nil
}

func readSelector(name string, entry map[string]any) deviceSelector {
	var selector deviceSelector
	if device, ok := entry["os-name"].(string); ok && device != name {
		selector.OSName = device
	}
	if mac, ok := entry["mac"].(map[string]any); ok {
		if match, ok := mac["match"].(string); ok {
			selector.MatchMAC = match
		}
	}
	return selector
}

// selectorOf answers the selector of name. A VLAN unit <parent>.<vlan-id> goes with the device
// of its parent.
func selectorOf(selectors map[string]deviceSelector, name string) deviceSelector {
	if selector, ok := selectors[name]; ok {
		return selector
	}
	if at := strings.LastIndexByte(name, '.'); at > 0 {
		return selectors[name[:at]]
	}
	return deviceSelector{}
}

var (
	errHoldWithoutInterface = errors.New("policy-routes operation hold-policy names no interface")
	errNoOperationUndo      = errors.New("policy-routes keeps no undo of this operation")
)

// interfacesToHold answers the interfaces of a hold-policy operation.
func interfacesToHold(op *sdk.ConfigOperation) (movingInterfaces, error) {
	var request holdRequest
	if err := json.Unmarshal(op.Params.Spec, &request); err != nil {
		return nil, fmt.Errorf("policy-routes operation %s: %w", op.Type, err)
	}
	if len(request.Interfaces) == 0 {
		return nil, errHoldWithoutInterface
	}
	return request.Interfaces, nil
}

func verifyPolicyOperation(op *sdk.ConfigOperation) error {
	//exhaustive:ignore
	switch op.Type {
	case operationHoldPolicy:
		_, err := interfacesToHold(op)
		return err
	case operationInstallPolicy:
		return nil // It installs what the verify of the sections staged.
	default: // The set is open: the engine sends the type.
		return fmt.Errorf("policy-routes operation %s not supported", op.Type)
	}
}

// policyOperations applies the operations of the plugin, and keeps the undo of each until the
// reload is over. Safe for concurrent use.
type policyOperations struct {
	state *policyState
	// install applies the staged configuration, and answers its undo.
	install func() (*sdk.Journal, error)

	mu       sync.Mutex
	journals map[operationKey]*sdk.Journal
}

type operationKey struct {
	Transaction string
	Operation   string
}

// apply applies op. An operation that fails leaves nothing to undo.
func (o *policyOperations) apply(transaction string, op *sdk.ConfigOperation) error {
	if err := verifyPolicyOperation(op); err != nil {
		return err
	}
	var journal *sdk.Journal
	var err error
	if op.Type == operationHoldPolicy {
		journal, err = o.hold(op)
	} else {
		journal, err = o.install()
	}
	if err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.journals == nil {
		o.journals = make(map[operationKey]*sdk.Journal)
	}
	o.journals[operationKey{Transaction: transaction, Operation: op.ID}] = journal
	return nil
}

func (o *policyOperations) hold(op *sdk.ConfigOperation) (*sdk.Journal, error) {
	changing, err := interfacesToHold(op)
	if err != nil {
		return nil, err
	}
	journal := sdk.NewJournal()
	if err := journal.Record(func() error { return o.state.hold(changing) }, o.state.release); err != nil {
		// Nothing moved, and the engine sends no undo of an operation that failed. The
		// completion does not come either when another inverse fails, and the worker would
		// wait for it.
		o.state.endReload()
		return nil, err
	}
	return journal, nil
}

// rollback undoes operations in the order they are given in, and goes on after one that
// failed.
func (o *policyOperations) rollback(transaction string, operations []sdk.ConfigOperation) error {
	var failed []error
	for i := range operations {
		key := operationKey{Transaction: transaction, Operation: operations[i].ID}
		o.mu.Lock()
		journal := o.journals[key]
		delete(o.journals, key)
		o.mu.Unlock()
		if journal == nil {
			failed = append(failed, fmt.Errorf("%w: %s", errNoOperationUndo, operations[i].ID))
			continue
		}
		failed = append(failed, journal.Rollback()...)
	}
	return errors.Join(failed...)
}

// complete forgets the undo of a transaction that is over.
func (o *policyOperations) complete(transaction string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for key := range o.journals {
		if key.Transaction == transaction {
			delete(o.journals, key)
		}
	}
}
