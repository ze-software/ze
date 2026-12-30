// Design: docs/architecture/config/apply-ordering.md -- iface-owned operation decomposition
// Related: register.go -- SDK operation handlers

package iface

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The operation labels of the `interface` root. They belong here, next to the
// decomposer that emits them and the applier that dispatches on them: a label
// list in a shared package is a central enumeration a new root would edit
// because it looks like the place labels belong (ai/rules/principles.md). The
// engine never compares one. It orders by the verb and the target kind that
// each operation below also carries.
//
// The first four each apply one resource. `configure-interfaces` applies the
// interface configuration as a whole, which is how this root covers a key it
// has no primitive for: an MTU, a mirror, a tunnel spec, a DHCP client. It is
// what makes the decomposition TOTAL, and the contract every decomposer owes
// is exactly that (participantsWithoutOperations in
// internal/component/config/transaction/orchestrator.go).
const (
	operationAddInterface    sdk.ConfigOperationType = "add-interface"
	operationRemoveInterface sdk.ConfigOperationType = "remove-interface"
	operationAddAddress      sdk.ConfigOperationType = "add-address"
	operationRemoveAddress   sdk.ConfigOperationType = "remove-address"
	operationConfigureIfaces sdk.ConfigOperationType = "configure-interfaces"
)

// operationIDAddress is the word for an address in the ID of an operation.
const operationIDAddress = "address"

func init() {
	if err := tx.RegisterOperationDecomposer(configRootInterface, decomposeIfaceOperations, networkinstance.ConfigRoot); err != nil {
		// No event on the report bus: the panic ends the process that holds the bus.
		slog.Error("register iface operation decomposer", "error", err, "code", diagnostic.CodeDoctorInternalDefect)
		panic("BUG: register iface operation decomposer failed")
	}
	// This rule states a fact about two operations over DIFFERENT resources,
	// which is what no produce and consume pair can carry: every address this commit removes leaves the host before any
	// address this commit adds arrives. That is phases 3 and 4 of the
	// requirement, in the order the requirement gives them
	// (docs/architecture/config/apply-ordering.md).
	//
	// The five rules that stated a produce and consume fact are gone. Each
	// operation below declares what it owns and what it needs instead, and
	// BuildOperationGraph derives their edges from the pair.
	//
	// Two rules became this one. The first ordered a removal before the
	// addition of the SAME address, which is one address living on one
	// interface. The second held the new address on an interface until the
	// old one left, so that no interface was ever bare: that was
	// make-before-break, which the requirement does not ask for. Removing
	// only the second would have left a renumber unordered, because the old
	// address and the new one are two different addresses and no rule related
	// them, and the planner emits its additions first.
	if err := tx.RegisterConstraintRule(tx.ConstraintRule{
		ID:       "iface-remove-address-before-add-address",
		Before:   tx.OperationSelector{Type: operationRemoveAddress, ResourceKind: tx.ResourceAddress},
		After:    tx.OperationSelector{Type: operationAddAddress, ResourceKind: tx.ResourceAddress},
		Relation: tx.ResourceRelationAny,
	}); err != nil {
		slog.Error("register iface constraint rule", "error", err)
	}
	// The configure operation applies the END state of the whole root, so it
	// is safe only once every operation that moves one resource has run. One
	// rule for each operation this root emits says that. They are placement
	// rather than a produce and consume fact: the configure operation targets
	// no resource, and what it declares in Produces orders what BINDS the
	// addressing it creates, never the four operations below.
	//
	// Run it before a destroy and it takes an address off the host at a
	// position the graph chose for something else, which is the disturbance
	// the ordering exists to place. Run it before a create and it adds the
	// address the create is about to add. Run it last and every resource it
	// reads is already where the plan left it, so its own pass over them
	// changes nothing and only the keys no operation carries are applied.
	//
	// It orders nothing after itself, which is what keeps it out of every
	// cycle the solver would have to reject.
	for _, before := range []tx.OperationSelector{
		{Type: operationAddAddress, ResourceKind: tx.ResourceAddress},
		{Type: operationRemoveAddress, ResourceKind: tx.ResourceAddress},
		{Type: operationAddInterface, ResourceKind: tx.ResourceInterface},
		{Type: operationRemoveInterface, ResourceKind: tx.ResourceInterface},
	} {
		if err := tx.RegisterConstraintRule(tx.ConstraintRule{
			ID:       textbuf.Join([]string{componentNameInterface, string(before.Type), "before-configure"}, "-"),
			Before:   before,
			After:    tx.OperationSelector{Type: operationConfigureIfaces},
			Relation: tx.ResourceRelationAny,
		}); err != nil {
			slog.Error("register iface constraint rule", "error", err)
		}
	}
	if err := tx.RegisterSettlementRule(tx.SettlementRule{
		ID:           "iface-add-address-settles-addr-added",
		Operation:    tx.OperationSelector{Type: operationAddAddress, ResourceKind: tx.ResourceAddress},
		Readiness:    tx.ConfigOperationReadiness{Namespace: ifaceevents.Namespace, EventType: "addr-added"},
		ResourceFrom: tx.SettlementResourceAddress,
		Timeout:      5 * time.Second,
	}); err != nil {
		slog.Error("register iface settlement rule", "error", err)
	}
	if err := tx.RegisterSettlementRule(tx.SettlementRule{
		ID:           "iface-add-interface-settles-created",
		Operation:    tx.OperationSelector{Type: operationAddInterface, ResourceKind: tx.ResourceInterface},
		Readiness:    tx.ConfigOperationReadiness{Namespace: ifaceevents.Namespace, EventType: "created"},
		ResourceFrom: tx.SettlementResourceInterface,
		Timeout:      5 * time.Second,
	}); err != nil {
		slog.Error("register iface settlement rule", "error", err)
	}
	registerInstanceRules()
}

func ifaceConfigOperationDecls() []sdk.ConfigOperationDecl {
	return []sdk.ConfigOperationDecl{{
		Root:      configRootInterface,
		Decompose: true,
		Operations: []sdk.ConfigOperationType{
			operationAddInterface,
			operationRemoveInterface,
			operationAddAddress,
			operationRemoveAddress,
			operationConfigureIfaces,
			operationPlaceInterfaces,
			operationAddInstanceAddress,
			operationRemoveInstanceAddress,
			operationReturnAddress,
		},
	}}
}

// decomposeIfaceOperations turns one interface diff into the operations the
// graph orders. It covers the WHOLE root on every call: an address change and
// an interface of a type this package can create become one operation each,
// and everything else rides the configure operation appended at the end.
//
// It used to answer nothing at all when any key in the diff was one it had no
// primitive for. A commit that edited an MTU and moved an address therefore
// emitted no address operation, the core read the plan and found no address
// disturbed, and every peer bound to that address stayed up while the coarse
// section apply moved the address underneath it. That is the failure phase 2
// of the requirement exists to prevent, and an MTU edit on its own took the
// identical path and was correct there
// (docs/architecture/config/apply-ordering.md).
//
// So the address question is answered for the keys this package can read,
// whatever else the diff carries, and no key is classified: a diff with any
// key at all produces the configure operation, so nothing in the root can be
// dropped by misreading what a key means. Where a key DOES disturb an address
// the address operations say so, and where it does not they are absent, which
// is the same answer the two cases gave before.
//
// The network instances are read from the `network` root, so a commit that
// changes only that root is decomposed too. place-interfaces is in the answer
// when the instances or their devices change, and when the kernel lost the VRF
// device of an instance that stays. A device that changes instance
// loses every address and gets it again, an address both sides have included.
func decomposeIfaceOperations(_ context.Context, req tx.DecomposeRequest) ([]tx.ConfigOperation, error) {
	if req.Root != configRootInterface {
		return nil, nil
	}
	keys, err := ifaceDiffKeys(req.Diff)
	if err != nil {
		return nil, fmt.Errorf("iface operation decompose diff: %w", err)
	}
	network := req.Further[networkinstance.ConfigRoot]
	if len(keys) == 0 && network.Active == network.Candidate {
		return nil, nil
	}
	active, err := parseIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: req.ActiveRoot}})
	if err != nil {
		return nil, fmt.Errorf("iface operation decompose active: %w", err)
	}
	candidate, err := parseIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: req.CandidateRoot}})
	if err != nil {
		return nil, fmt.Errorf("iface operation decompose candidate: %w", err)
	}
	if active.Instances, err = readInstanceSide(network.Active); err != nil {
		return nil, fmt.Errorf("iface operation decompose active: %w", err)
	}
	if candidate.Instances, err = readInstanceSide(network.Candidate); err != nil {
		return nil, fmt.Errorf("iface operation decompose candidate: %w", err)
	}
	// Resolve both sides' hardware selectors against the devices present now,
	// so every operation names the kernel device it will be applied to. The
	// executor hands that name straight to the backend (applyIfaceOperation),
	// and the settlement rule waits on a monitor event that carries the KERNEL
	// name, so a logical name here would configure the wrong device and then
	// never settle. One listing serves both sides, which keeps the diff between
	// them a diff about config rather than about resolution.
	//
	// A listing this decomposer cannot take ABORTS the transaction, and
	// decomposeIfaceListing is where that happens.
	// The plan is one step: a read that VPP leaves unanswered aborts it too.
	step := openCommitStep(GetBackend())
	defer step.close()
	infos, err := decomposeIfaceListing(keys, active, candidate, step.backend)
	if err := step.judgeRead("interface plan", err); err != nil {
		return nil, err
	}
	activeDevices, candidateDevices := active.bindDevices(infos), candidate.bindDevices(infos)
	// An object that the kernel already has gets no operation: the kernel refuses to make it
	// again, and no event would settle one that made nothing. The configure operation takes it
	// over, and leaves it when the commit is undone (adopted.go).
	// A config that comes back leaves what the commits after it took over, so that gets no
	// operation either (adoption.go).
	released := adoptions.Load().released(req.Origin, active, candidate)
	held, err := heldForPlan(infos, step.backend)
	if err != nil {
		return nil, step.judgeRead("interface plan", fmt.Errorf("iface operation decompose: %w", err))
	}
	released = released.withoutRemoved(held) // The verify read nothing into candidate, which is parsed here.
	candidate.held = held                    // remadeDevices then answers the names candidate takes.
	if released != nil {
		active.held, active.undone = released.held, true
		candidate.unbindWaiting(active, held, candidateDevices, activeDevices)
	}
	// The operations over one resource run on the backend that goes. The configure operation
	// loads the new one, so with another backend it makes every device and address. What leaves
	// still has an operation: a program that binds the address has to stop first.
	switched := active.Backend != candidate.Backend
	before, after := active.instanceLayout(activeDevices), candidate.instanceLayout(candidateDevices)
	moved := !before.equal(&after)
	if !moved && !candidate.placedByConfigure(active) {
		// The config says that nothing moves, but the kernel can have lost a VRF device.
		switch req.Origin.Cause {
		case tx.ReloadReverts, tx.ReloadRejected:
			moved = candidate.lostInstanceOnReturn(step.backend)
		case tx.ReloadApplies, originUnknown:
			moved, err = candidate.lostInstance(step.backend)
			if err := step.judgeRead("interface plan", err); err != nil {
				return nil, err
			}
		}
	}
	if len(keys) == 0 && !moved {
		return nil, nil
	}
	activeAddrs, activeManaged, _ := active.desiredState(activeDevices)
	candidateAddrs, candidateManaged, _ := candidate.desiredState(candidateDevices)

	var ops []tx.ConfigOperation

	// configureCreates holds the interfaces the configure operation brings up,
	// because this package has no create primitive for their type. An address
	// on one of them waits for the same operation: an add-address operation
	// would name a device that does not exist yet, and it earns no edge to
	// the create because there is no create operation to earn it from.
	//
	// configureProduces is what the configure operation declares for them. A
	// binder of one of those addresses is ordered after it by the derived
	// edge that declaration earns, which is the ordering an operation naming
	// no resource could never have (ifaceConfigureOperation).
	configureCreates := make(map[string]bool)
	var configureProduces []tx.ResourceRef
	ops = append(ops, returnAddressOperations(released, held, candidateAddrs)...)
	// stays reports whether device keeps its instance, and so its addresses.
	stays := func(device string) bool {
		return before.places[device] == after.places[device] ||
			after.inDefault(device) && released.keepsInstance(held, device)
	}
	// The configure operation deletes these and makes others of their names, so each address
	// on one leaves the host and comes back, though the config did not change it.
	remade := candidate.remadeDevices(active)
	for _, ifaceName := range sortedManagedNames(candidateManaged) {
		if activeManaged[ifaceName] && !remade[ifaceName] {
			continue
		}
		ifType := candidate.ifaceType(ifaceName)
		byConfigure := switched || remade[ifaceName] || !ifaceTypeSupportsOperations(ifType)
		if byConfigure {
			configureCreates[ifaceName] = true
			configureProduces = append(configureProduces, tx.ResourceRef{Kind: tx.ResourceInterface, Name: ifaceName})
			continue
		}
		if held.takesOver(ifaceName, ifType, candidate.vethPeer(ifaceName)) {
			continue
		}
		op := ifaceInterfaceOperation(operationAddInterface, ifaceName, ifType)
		op.Params.Peer = candidate.vethPeer(ifaceName)
		ops = append(ops, op)
	}

	// Additions keep configured order (desiredState), and the solver keeps
	// the order of operations within one phase (popLowestPhase), so the
	// first configured address is installed first and becomes the primary.
	//
	// arriving holds the addresses that this commit brings to the default
	// instance, whichever operation adds them.
	heldPorts := after.heldPorts(active, activeDevices)
	arriving := make(map[string]bool)
	for _, ifaceName := range sortedAddressIfaces(candidateAddrs) {
		byConfigure := switched || configureCreates[ifaceName] || heldPorts[ifaceName]
		for _, cidr := range candidateAddrs[ifaceName] {
			if slices.Contains(activeAddrs[ifaceName], cidr) && stays(ifaceName) && !remade[ifaceName] {
				continue
			}
			if after.inDefault(ifaceName) {
				arriving[addressIP(cidr)] = true
			}
			if byConfigure {
				configureProduces = append(configureProduces, tx.ResourceRef{
					Kind:            tx.ResourceAddress,
					Address:         cidr,
					NetworkInstance: after.places[ifaceName].Instance,
				})
				continue
			}
			// A device that somebody put in the instance already does not move.
			inInstance := held.instanceOf(ifaceName) == after.places[ifaceName].Instance && !slices.Contains(activeAddrs[ifaceName], cidr)
			if held.hasAddress(ifaceName, cidr) && (stays(ifaceName) || inInstance) {
				continue
			}
			ops = append(ops, after.addAddressOperation(ifaceName, cidr))
		}
	}
	// Every address leaving the host is named here, including one leaving on
	// an interface the configure operation deletes. That operation is what the
	// core reads the disturbed set out of, so an address removed without one
	// is an address no binder is ever told about (DisturbedAddresses in
	// internal/component/config/transaction/operation.go).
	for _, ifaceName := range sortedAddressIfaces(activeAddrs) {
		for _, cidr := range activeAddrs[ifaceName] {
			if slices.Contains(candidateAddrs[ifaceName], cidr) && stays(ifaceName) && !remade[ifaceName] {
				continue
			}
			// A device that changes instance loses its addresses, and gets these again last.
			if released.sparesAddress(ifaceName, cidr) && stays(ifaceName) {
				continue
			}
			ops = append(ops, before.removeAddressOperation(ifaceName, cidr, arriving))
		}
	}

	for _, ifaceName := range sortedManagedNames(activeManaged) {
		if candidateManaged[ifaceName] {
			continue
		}
		if released.sparesDevice(ifaceName) && !candidate.runsPPPoEClient(ifaceName) {
			continue
		}
		ifType := active.ifaceType(ifaceName)
		if !ifaceTypeSupportsOperations(ifType) {
			continue
		}
		op := ifaceInterfaceOperation(operationRemoveInterface, ifaceName, ifType)
		op.Params.Peer = active.vethPeer(ifaceName)
		ops = append(ops, op)
	}

	if moved && !candidate.placedByConfigure(active) {
		ops = append(ops, ifacePlaceOperation())
	}
	ops = append(ops, ifaceConfigureOperation(configureProduces))
	for i := range ops {
		setOrigin(&ops[i], req.Origin)
	}
	return ops, nil
}

// decomposeIfaceListing takes the one interface listing that resolves both
// sides' hardware selectors, and refuses to decompose the root without it
// where the listing decides what this commit answers.
//
// Only an ethernet entry carries a selector. A config with none reads no
// listing and needs none, because every other name is its own kernel device
// (bindDevices, deviceFor).
//
// Where one IS carried and the listing is unavailable, every ethernet entry
// reads as unbound. desiredState then drops its addresses from BOTH sides of
// the comparison, and the caller emits no address operation for them. The core
// reads that plan and answers that the commit disturbs nothing
// (DisturbedAddresses), so no binder of those addresses is stopped. Two other
// paths move the addresses meanwhile, each with a listing of its own:
// applyPendingConfig and reconcileOnReadyWithJournal. The silence is read
// downstream as a fact about the whole commit, which is the silently wrong
// value ai/rules/principles.md bans.
//
// The owner's rule decides the direction: "If it is not easy to establish what
// action will lead to what, be safe and deconf/reconf"
// (docs/architecture/config/apply-ordering.md). Deconf is out of reach here. An
// operation for an entry with no device would name a device this package
// guessed, and the executor hands that name straight to the backend. What is
// left is to apply nothing. The error aborts the transaction before the
// executor runs, so the running config is what it was.
//
// listingDecidesTheAnswer is what keeps that refusal to the commits it
// protects. A backend that cannot list is a state Ze designs for: ifacevpp
// answers ErrBackendNotReady until the GoVPP handshake completes (backend.go),
// and refusing every commit for that window is a cost the hazard does not
// carry. A named network instance needs the listing for every commit, because
// it says which devices the instance has.
func decomposeIfaceListing(keys []string, active, candidate *ifaceConfig, b Backend) ([]InterfaceInfo, error) {
	boundNames := ethernetNames(active.Ethernet, candidate.Ethernet)
	if len(boundNames) == 0 {
		return nil, nil
	}
	named := len(active.Instances.Named()) > 0 || len(candidate.Instances.Named()) > 0
	if !named && !listingDecidesTheAnswer(keys, boundNames) {
		return nil, nil
	}
	if b == nil {
		return nil, fmt.Errorf("iface operation decompose listing: no backend to bind an ethernet selector against")
	}
	infos, err := b.ListInterfaces()
	if err != nil {
		return nil, fmt.Errorf("iface operation decompose listing: %w", err)
	}
	return afterOwedUndo(infos), nil
}

// ethernetNames returns every logical name an ethernet entry carries, on
// either side. Ethernet is the only kind bindDevices maps, so this is the set
// of names the listing decides an address for.
func ethernetNames(active, candidate []ifaceEntry) map[string]bool {
	names := make(map[string]bool, len(active)+len(candidate))
	for i := range active {
		names[active[i].Name] = true
	}
	for i := range candidate {
		names[candidate[i].Name] = true
	}
	return names
}

// listingDecidesTheAnswer reports whether the listing can change the
// operations this commit produces, given the keys the diff names and the names
// the listing binds.
//
// Without a listing every ethernet entry is unbound and desiredState drops its
// addresses. The drop is SYMMETRIC: an entry identical on both sides loses the
// same addresses from both, and the difference between the sides, which is
// what the operations are derived from, is what it was. So the listing decides
// the answer only where it binds a name this commit changes.
//
// A diff key names the root, then the kind, then the entry:
// "interface/ethernet/eth0/unit/default/ipv4/address/0" (DiffMaps in
// internal/component/config/diff.go joins the whole path). Three arms answer
// it from the key alone:
//
//   - the key names the ethernet kind, whatever it says below it;
//   - the key's entry name is an ethernet entry's name. bindDevices is keyed by
//     the LOGICAL name and deviceFor reads that map for every kind, so an entry
//     of another kind sharing an ethernet entry's name is unbound with it;
//   - the key is too short to name an entry, or is not under this root. The
//     entry names then sit in the VALUE, which this function does not read, so
//     it answers that the listing is needed.
//
// The diff is what says whether this root changed at all (the caller's first
// guard), so reading it for which name changed adds no trust it did not have.
func listingDecidesTheAnswer(keys []string, boundNames map[string]bool) bool {
	for _, key := range keys {
		segments := strings.Split(key, config.PathSep)
		if len(segments) < 3 {
			return true
		}
		if segments[0] != configRootInterface {
			return true
		}
		if segments[1] == zeTypeEthernet {
			return true
		}
		if boundNames[segments[2]] {
			return true
		}
	}
	return false
}

// ifaceConfigureOperation is the operation that applies the interface
// configuration as a whole. It is what carries every key the four resource
// operations above have no primitive for, so this root leaves nothing for a
// coarse section apply to pick up.
//
// It targets no resource, because it applies a section rather than one thing.
// It DECLARES the addressing it creates all the same: the devices this package
// has no create primitive for, a tunnel, a wireguard device or an xfrm device,
// and the addresses that arrive on one of them. An operation that declared
// nothing was an operation nothing could be ordered against, and a peer bound
// to such an address sorted ahead of the operation that creates it, so the
// bind failed on an address the host did not have yet and the transaction
// rolled back (docs/architecture/config/apply-ordering.md, "The five phases").
//
// It declares no Consumes, and it declares nothing for the devices it DELETES.
// A modify that named a resource in Produces would say it makes that resource
// available, which is the wrong direction for a deletion; the four placement
// rules registered in init() are what keep it behind every destroy.
func ifaceConfigureOperation(produces []tx.ResourceRef) tx.ConfigOperation {
	return tx.ConfigOperation{
		ID:       textbuf.Join([]string{componentNameInterface, "configure"}, "-"),
		Root:     configRootInterface,
		Owner:    componentNameInterface,
		Type:     operationConfigureIfaces,
		Verb:     tx.VerbModify,
		Produces: produces,
	}
}

func ifaceAddressOperation(opType tx.ConfigOperationType, ifaceName, cidr string) tx.ConfigOperation {
	verb := tx.VerbCreate
	word := "add"
	if opType == operationRemoveAddress {
		verb = tx.VerbDestroy
		word = "remove"
	}
	return tx.ConfigOperation{
		ID:    textbuf.Join([]string{componentNameInterface, word, operationIDAddress, sanitizeOperationID(ifaceName), sanitizeOperationID(cidr)}, "-"),
		Root:  configRootInterface,
		Owner: componentNameInterface,
		Type:  opType,
		Verb:  verb,
		Target: tx.ResourceRef{
			Kind:      tx.ResourceAddress,
			Interface: ifaceName,
			Address:   cidr,
		},
		// The address is what this operation owns, and the interface is what
		// it needs somebody else to have made. Declaring both is what orders
		// this operation against the interface it sits on and against every
		// root that binds the address, with no rule naming either side.
		Produces: []tx.ResourceRef{{Kind: tx.ResourceAddress, Address: cidr}},
		Consumes: []tx.ResourceRef{{Kind: tx.ResourceInterface, Name: ifaceName}},
		Params:   tx.ConfigOperationParams{Interface: ifaceName, CIDR: cidr},
	}
}

func ifaceInterfaceOperation(opType tx.ConfigOperationType, ifaceName, ifaceType string) tx.ConfigOperation {
	verb := tx.VerbCreate
	word := "add"
	if opType == operationRemoveInterface {
		verb = tx.VerbDestroy
		word = "remove"
	}
	return tx.ConfigOperation{
		ID:    textbuf.Join([]string{componentNameInterface, word, sanitizeOperationID(ifaceName)}, "-"),
		Root:  configRootInterface,
		Owner: componentNameInterface,
		Type:  opType,
		Verb:  verb,
		Target: tx.ResourceRef{
			Kind: tx.ResourceInterface,
			Name: ifaceName,
		},
		// The interface is what this operation owns. A create runs before
		// every operation that consumes it, and a destroy runs after every
		// destroy that does.
		Produces: []tx.ResourceRef{{Kind: tx.ResourceInterface, Name: ifaceName}},
		Params:   tx.ConfigOperationParams{Name: ifaceName, Property: ifaceType},
	}
}

// ifaceDiffKeys returns every config key this diff names, on any side, and
// answers the parse error rather than a key list when a section will not
// unmarshal. An empty answer is a root with no diff, and the keys decide which
// names this commit changes (listingDecidesTheAnswer).
//
// A root asked with no diff is the binder case: the planner asks every root
// that decomposes a second time once an address is disturbed, and this one is
// asked then even when its own config did not change (bindingRoots in
// internal/component/plugin/server/reload_tx.go). Answering with operations
// there would apply a section nothing changed.
//
// It replaced a predicate that asked whether EVERY key was one this package
// had a primitive for, and refused the whole root otherwise. No key is
// classified now, because the configure operation applies them all.
//
// A section that will not parse is answered with the error. "No change" is the
// answer that drops every address operation this root owns, so the core reads
// the commit as quiet and every binder stays up while the section apply moves
// the address under it: a value that is silently wrong must not be reachable
// (ai/rules/principles.md). The first-party producer marshals a map and cannot
// emit one (buildDiffSections, internal/component/plugin/server/reload_tx.go),
// so this aborts the transaction rather than guessing on behalf of a plugin
// that sent something else.
func ifaceDiffKeys(diff tx.DiffSection) ([]string, error) {
	var keys []string
	for _, raw := range []string{diff.Added, diff.Removed, diff.Changed} {
		if raw == "" {
			continue
		}
		var entries map[string]any
		if err := json.Unmarshal([]byte(raw), &entries); err != nil {
			return nil, err
		}
		for key := range entries {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

func sortedManagedNames(managed map[string]bool) []string {
	names := make([]string, 0, len(managed))
	for name := range managed {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func (cfg *ifaceConfig) ifaceType(name string) string {
	for i := range registeredKinds {
		kind := &registeredKinds[i]
		if kind.HasName == nil {
			continue
		}
		if kind.HasName(cfg, name) {
			return kind.Name
		}
	}
	return ""
}

func ifaceTypeSupportsOperations(ifType string) bool {
	kind, ok := lookupKindByName(ifType)
	if !ok {
		return false
	}
	return kind.SupportsOperations
}

func sortedAddressIfaces(addrs map[string][]string) []string {
	ifaces := make([]string, 0, len(addrs))
	for ifaceName := range addrs {
		ifaces = append(ifaces, ifaceName)
	}
	slices.Sort(ifaces)
	return ifaces
}

func sanitizeOperationID(value string) string {
	replacer := strings.NewReplacer("/", "_", ":", "_", " ", "_")
	return replacer.Replace(value)
}

func operationJournalKey(txID, opID string) string {
	return txID + "\x00" + opID
}

func verifyIfaceOperation(op *sdk.ConfigOperation) error {
	if op == nil {
		return fmt.Errorf("interface operation is required")
	}
	//exhaustive:ignore
	switch op.Type {
	case operationAddInterface, operationRemoveInterface:
		if ifaceOperationName(op) == "" {
			return fmt.Errorf("interface operation %s requires name", op.Type)
		}
		if op.Params.Property == TypeVeth && op.Params.Peer == "" {
			return fmt.Errorf("interface operation %s requires the peer of a veth", op.Type)
		}
	case operationAddAddress, operationRemoveAddress, operationAddInstanceAddress, operationRemoveInstanceAddress, operationReturnAddress:
		if ifaceOperationInterface(op) == "" || ifaceOperationCIDR(op) == "" {
			return fmt.Errorf("interface operation %s requires interface and cidr", op.Type)
		}
	case operationConfigureIfaces, operationPlaceInterfaces:
		// They name no resource, so there is nothing to require. What they
		// apply is the config the verify phase already validated, and the
		// applier refuses them when that config is absent.
	default:
		return fmt.Errorf("interface operation %s not supported", op.Type)
	}
	return nil
}

// applyIfaceOperation applies an operation over one resource. creator makes the
// interfaces, so that one of a named instance joins it before it is up.
//
// Each undo accepts that its result is there already. A rollback undoes the
// configure operation first, and that applies the previous config whole.
//
// With an error for a missing answer it answers the journal too: the data plane can have
// made the change, and commitStep.finish undoes it. With any other error the journal is nil.
func applyIfaceOperation(op *sdk.ConfigOperation, b Backend, creator DeviceCreator) (*sdk.Journal, error) {
	if err := verifyIfaceOperation(op); err != nil {
		return nil, err
	}
	j := sdk.NewJournal()
	var err error
	//exhaustive:ignore
	switch op.Type {
	case operationAddInterface:
		name := ifaceOperationName(op)
		err = applyBackendStep(b, j,
			func() error { return createInterfaceByType(creator, name, op.Params.Property, op.Params.Peer) },
			func() error { return deleteIfThere(b, name) },
		)
	case operationRemoveInterface:
		name := ifaceOperationName(op)
		var before removedInterface
		removed := false
		err = applyBackendStep(b, j,
			func() error {
				var applyErr error
				if before, _, applyErr = readRemoved(b, name); applyErr != nil {
					return applyErr
				}
				removed, applyErr = deleteDevice(b, name)
				removed = removed || isMissingAnswer(applyErr)
				return applyErr
			},
			func() error {
				if !removed {
					return nil // Somebody else deleted it before the commit.
				}
				return unlessUndone(createInterfaceByType(creator, name, op.Params.Property, op.Params.Peer),
					func() (bool, error) {
						now, found, err := readRemoved(b, name)
						return found && now == before, err
					})
			},
		)
	case operationAddAddress, operationAddInstanceAddress, operationReturnAddress:
		ifaceName := ifaceOperationInterface(op)
		cidr := ifaceOperationCIDR(op)
		err = applyBackendStep(b, j,
			func() error { return b.AddAddress(ifaceName, cidr) },
			func() error { return removeAddressIfThere(b, ifaceName, cidr) },
		)
	case operationRemoveAddress, operationRemoveInstanceAddress:
		ifaceName := ifaceOperationInterface(op)
		cidr := ifaceOperationCIDR(op)
		removed := false
		err = applyBackendStep(b, j,
			func() error {
				var applyErr error
				removed, applyErr = removeAddress(b, ifaceName, cidr)
				removed = removed || isMissingAnswer(applyErr)
				return applyErr
			},
			func() error {
				if !removed {
					return nil // Somebody else removed it before the commit.
				}
				return unlessUndone(b.AddAddress(ifaceName, cidr),
					func() (bool, error) { return deviceHolds(b, ifaceName, cidr) })
			},
		)
	case operationConfigureIfaces, operationPlaceInterfaces:
		// These two apply the pending config, which lives in the plugin
		// closure beside the verify that produced it, so the callback in
		// register.go applies them and never reaches here. Reaching
		// here means that dispatch was lost, and a silent success would apply
		// none of what this operation carries (ai/rules/principles.md).
		return nil, fmt.Errorf("interface operation %s is applied by the pending-config applier", op.Type)
	default:
		return nil, fmt.Errorf("interface operation %s not supported", op.Type)
	}
	if err != nil && !isMissingAnswer(err) {
		return nil, err
	}
	return j, err
}

// unlessUndone answers err, the outcome of an undo, or nil when undone reports
// that the undo had nothing left to do.
func unlessUndone(err error, undone func() (bool, error)) error {
	if err == nil {
		return nil
	}
	if done, readErr := undone(); readErr == nil && done {
		return nil
	}
	return err
}

// deviceHolds reports whether the device has the address cidr.
func deviceHolds(b Backend, device, cidr string) (bool, error) {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return false, err
	}
	infos, err := b.ListInterfaces()
	if err != nil {
		return false, err
	}
	info := findInterface(infos, device)
	return info != nil && holdsAddress(info, prefix.Addr(), prefix.Bits()), nil
}

// createInterfaceByType makes an interface. peer is the other end of a veth.
func createInterfaceByType(creator DeviceCreator, name, ifType, peer string) error {
	switch ifType {
	case TypeDummy:
		return creator.CreateDummy(name)
	case TypeBridge:
		return creator.CreateBridge(name)
	case TypeVeth:
		return creator.CreateVeth(name, peer)
	default:
		return fmt.Errorf("interface operation: unsupported type %q for %s", ifType, name)
	}
}

func ifaceOperationName(op *sdk.ConfigOperation) string {
	if op.Params.Name != "" {
		return op.Params.Name
	}
	return op.Target.Name
}

func ifaceOperationInterface(op *sdk.ConfigOperation) string {
	if op.Params.Interface != "" {
		return op.Params.Interface
	}
	return op.Target.Interface
}

// ifaceOperationDevice answers the interface that op makes or deletes, or the one whose
// address it changes.
func ifaceOperationDevice(op *sdk.ConfigOperation) string {
	if name := ifaceOperationName(op); name != "" {
		return name
	}
	return ifaceOperationInterface(op)
}

func ifaceOperationCIDR(op *sdk.ConfigOperation) string {
	if op.Params.CIDR != "" {
		return op.Params.CIDR
	}
	return op.Target.Address
}
