// Design: docs/architecture/container/network.md -- the apply: assignments, bridges and tables
// Related: attach.go -- the participant that reads what the apply planned
// Related: address.go -- the assignment the apply stores
// Related: tables.go -- the tables the apply sends

package network

import (
	"context"
	"encoding/json"
	"net/netip"
	"sync"

	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

// manager holds what the network package knows between calls: the engine
// client, the config last applied, the links each instance's start makes,
// and the links that exist. Safe for concurrent use: the sibling apply runs
// on the config path while containers start and end on their own workers.
type manager struct {
	mu     sync.Mutex
	client container.EngineClient
	// cfg and records are the last applied configuration and address records,
	// retained for resolver resolution, listings, and detail summaries.
	cfg     Config
	records map[string]addressRecord
	// plans are the links each instance's start makes, by instance name, in
	// the order of its network list.
	plans map[string][]linkPlan
	// live are the links made for each instance that has not ended, with the
	// host-end interface name returned by the interface component.
	live map[string][]liveLink
	// emptyResolvers tracks instances whose resolved nameserver list was empty
	// at start (AC-15).
	emptyResolvers map[string]bool
	// follower tracks the router's selected DNS servers from system-dns
	// snapshots (configured or learned), never reading /etc/resolv.conf.
	follower *dnssource.Follower
	// bridgeConflictErrs records foreign/unmarked device conflicts returned by
	// OwnedBridgesReplace, keyed by bridge name (or "" when unnamed).
	bridgeConflictErrs map[string]string
	// bridgeApplyErr records the most recent non-conflict bridge apply failure.
	bridgeApplyErr string
	// tablesApplyErr records the most recent translation table build or apply
	// failure.
	tablesApplyErr string
	// attachErrs tracks the most recent link attach failure per instance.
	attachErrs map[string]string
	// sweepPending and resolversSwept ensure the production manager sweeps
	// stale resolver files from resolvBaseDir once on its first apply.
	sweepPending   bool
	resolversSwept bool
	// bridgesSent and tablesSent say whether the last set sent was not
	// empty, so an empty set is sent once to withdraw it and never to a
	// component a config with no network may not load.
	bridgesSent bool
	tablesSent  bool
	// forwarding says, per family, whether the forwarding default is
	// claimed, so a claim is made and withdrawn once and a config that never
	// had a network emits nothing.
	forwarding forwardingClaims
	// policy is what the last apply recorded for the port-blocked doctor
	// check: the ports it translated and the forward chains they cross.
	policy portPolicy
	// destViewQuery overrides the firewall applied-destinations command query
	// in unit tests. Nil in production, where answerPortBlocked calls
	// client.DispatchCommand when sourced destination groups are configured.
	destViewQuery func(context.Context) (appliedDestinationsView, error)
}

// linkPlan is one link of an instance: the request the created call sends.
type linkPlan struct {
	network   string
	bridge    string
	slot      uint16
	name      string
	hardware  string
	mtu       uint32
	addresses []netip.Prefix
	gateways  []netip.Addr
}

// liveLink is one created link along with the host-end device name returned
// by the interface component.
type liveLink struct {
	plan    linkPlan
	hostEnd string
}

func newManager() *manager {
	return &manager{
		plans:          map[string][]linkPlan{},
		live:           map[string][]liveLink{},
		emptyResolvers: map[string]bool{},
		follower:       &dnssource.Follower{},
		attachErrs:     map[string]string{},
	}
}

// receive stores the engine client the container plugin hands each run.
func (m *manager) receive(client container.EngineClient) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.client = client
}

// apply is the network sibling's apply. It stores each network's address
// assignments, then sends the complete set of bridges to the interface
// component and the complete set of tables to the firewall component, and
// claims the forwarding default of each family a network uses. It is
// idempotent: every call sends complete sets, and a forwarding claim changes
// only when the families the networks use change. A config with no network
// sends nothing unless a previous set or claim must be withdrawn.
func (m *manager) apply(ctx context.Context, cfg Config) error {
	m.sweepResolversOnce()
	m.mu.Lock()
	client := m.client
	sendBridges := len(cfg.Networks) > 0 || m.bridgesSent
	sendTables := hasTables(cfg) || m.tablesSent
	claimed := m.forwarding
	live := copyLive(m.live)
	m.mu.Unlock()
	wanted := forwardingWanted(cfg)

	requests := sendBridges || sendTables || wanted != claimed
	if !requests {
		m.clearBridgeErrors()
		m.clearTablesError()
		// Nothing is translated, so no port is judged. Keep cfg so resolver
		// settings for unattached or host-network instances still apply.
		m.install(cfg, nil, map[string][]linkPlan{}, false, false, portPolicy{})
		return nil
	}
	if client == nil {
		return refuseNoEngine("the container networks were not applied")
	}
	records, err := assignAll(ctx, client, cfg, live)
	if err != nil {
		return err
	}
	if sendBridges {
		if _, err := client.OwnedBridgesReplace(ctx, &rpc.OwnedBridgesReplaceInput{Bridges: bridgeSet(cfg)}); err != nil {
			m.recordBridgeError(cfg, err)
			return opererr.Wrap(err,
				"the interface component refused the container network bridges",
				"each container network is a bridge the interface component owns for the container plugin",
				"ze show doctor",
			)
		}
	}
	m.clearBridgeErrors()
	if sendTables {
		section, err := buildTables(cfg, records)
		if err != nil {
			m.recordTablesError(err)
			return opererr.Wrap(err,
				"the container translation tables could not be written",
				"the tables travel to the firewall component as a firewall config section",
				"ze show doctor",
			)
		}
		if _, err := client.FirewallTablesReplace(ctx, &rpc.FirewallTablesReplaceInput{Section: section}); err != nil {
			m.recordTablesError(err)
			return opererr.Wrap(err,
				"the firewall component refused the container translation tables",
				"the outbound translation of each network and the published ports are tables the firewall component owns for the container plugin",
				"ze show firewall ruleset",
			)
		}
	}
	m.clearTablesError()
	if err := m.forward(ctx, client, wanted, claimed); err != nil {
		return err
	}
	policy := portPolicy{ports: publishedPorts(cfg, records), chains: cfg.Forward}
	m.install(cfg, records, planLinks(cfg, records), len(cfg.Networks) > 0, hasTables(cfg), policy)
	return nil
}

// install records what an apply made, and what the port-blocked doctor
// check and listings read from then on.
func (m *manager) install(cfg Config, records map[string]addressRecord, plans map[string][]linkPlan, bridgesSent, tablesSent bool, policy portPolicy) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cfg = cfg
	m.records = records
	m.policy = policy
	m.plans = plans
	m.bridgesSent = bridgesSent
	m.tablesSent = tablesSent
	pruneAttachErrs(m.attachErrs, cfg.Instances)
}

// copyLive copies the live links, so the apply reads them without the lock.
func copyLive(live map[string][]liveLink) map[string][]liveLink {
	copied := make(map[string][]liveLink, len(live))
	for instance, links := range live {
		copied[instance] = append([]liveLink(nil), links...)
	}
	return copied
}

// bridgeSet answers the complete set of bridges: one per network, with its
// mtu and its gateway addresses.
func bridgeSet(cfg Config) []rpc.OwnedBridge {
	bridges := make([]rpc.OwnedBridge, 0, len(cfg.Networks))
	for _, network := range cfg.Networks {
		addresses := make([]netip.Prefix, 0, len(network.Prefixes))
		for index, prefix := range network.Prefixes {
			addresses = append(addresses, netip.PrefixFrom(network.Gateways[index], prefix.Bits()))
		}
		bridges = append(bridges, rpc.OwnedBridge{Name: network.Bridge, MTU: network.MTU, Addresses: addresses})
	}
	return bridges
}

// assignAll reads each network's record, assigns its attachments and writes
// the record back when it changed. A network that left the config keeps its
// record, which the next config holding it reads again.
func assignAll(ctx context.Context, client container.EngineClient, cfg Config, live map[string][]liveLink) (map[string]addressRecord, error) {
	records := make(map[string]addressRecord, len(cfg.Networks))
	for _, network := range cfg.Networks {
		key := zefs.KeyContainerNetworkAddress.Key(network.Name)
		value, found, err := client.StateGet(ctx, key)
		if err != nil {
			return nil, refuseState(network.Name, "read", err)
		}
		var stored addressRecord
		if found {
			stored = decodeRecord(value)
		}
		members := membersOf(cfg, network.Name)
		record, err := assign(network, members, stored, heldBy(live, members, network.Name))
		if err != nil {
			return nil, err
		}
		records[network.Name] = record
		if sameRecord(record, stored) {
			continue
		}
		encoded, err := json.Marshal(record)
		if err != nil {
			return nil, refuseState(network.Name, "encoded", err)
		}
		if err := client.StatePut(ctx, key, encoded); err != nil {
			return nil, refuseState(network.Name, "written", err)
		}
	}
	return records, nil
}

// membersOf answers the instances attached to network, in instance name
// order, with the addresses their operators set.
func membersOf(cfg Config, network string) []attached {
	var members []attached
	for _, instance := range cfg.Instances {
		for _, attachment := range instance.Attachments {
			if attachment.Network == network {
				members = append(members, attached{instance: instance.Name, set: attachment.Addresses})
			}
		}
	}
	return members
}

// heldBy answers the addresses on network that links of instances no longer
// attached to it still carry: those containers have not ended yet.
func heldBy(live map[string][]liveLink, members []attached, network string) []netip.Addr {
	attachedNow := make(map[string]bool, len(members))
	for _, member := range members {
		attachedNow[member.instance] = true
	}
	var held []netip.Addr
	for instance, links := range live {
		if attachedNow[instance] {
			continue
		}
		for _, link := range links {
			if link.plan.network != network {
				continue
			}
			for _, address := range link.plan.addresses {
				held = append(held, address.Addr())
			}
		}
	}
	return held
}

// planLinks answers each instance's links from the config and the records.
func planLinks(cfg Config, records map[string]addressRecord) map[string][]linkPlan {
	plans := make(map[string][]linkPlan, len(cfg.Instances))
	for _, instance := range cfg.Instances {
		links := make([]linkPlan, 0, len(instance.Attachments))
		for position, attachment := range instance.Attachments {
			network, _ := cfg.network(attachment.Network) // parseSections refused an attachment to an unknown network
			given := records[network.Name].Instances[instance.Name]
			addresses := make([]netip.Prefix, 0, len(network.Prefixes))
			for index, prefix := range network.Prefixes {
				addresses = append(addresses, netip.PrefixFrom(given.Addresses[index], prefix.Bits()))
			}
			links = append(links, linkPlan{
				network:   network.Name,
				bridge:    network.Bridge,
				slot:      given.Slot,
				name:      containerLinkName(position),
				hardware:  attachment.HardwareAddress,
				mtu:       network.MTU,
				addresses: addresses,
				gateways:  append([]netip.Addr(nil), network.Gateways...),
			})
		}
		plans[instance.Name] = links
	}
	return plans
}

func refuseNoEngine(problem string) error {
	return opererr.New(
		problem+": the container plugin holds no engine connection",
		"bridges, links and tables are requests to the interface and firewall components, made through the engine",
		"ze show doctor",
	)
}

func refuseState(network, step string, err error) error {
	return opererr.Wrap(err,
		"network "+network+": the address record could not be "+step,
		"each container's address is kept in the plugin's runtime state so it is the same after a restart",
		"ze show doctor",
	)
}
