// Design: docs/architecture/bgp/filter-path-asn.md -- the reject-asn filter plugin
// Detail: config.go -- the position vocabulary and the config parse
// Detail: match.go -- the AS_PATH scan and the position judgement
// Related: internal/component/bgp/policyview/aspath_text.go -- ASPathText, the subject the scan reads
//
// Package filter_path_asn implements the bgp-filter-path-asn plugin.
//
// The plugin loads named reject-asn definitions from
// policy { reject-asn NAME { indirect [ N N ]; regex [ "P" ]; } }
// at Stage 2 and on every reload. A BGP chain reaches a list only through a
// match instance whose reject-asn condition names it (condition.go), judged in
// process over the route view, so the plugin answers no filter-update. The
// plugin process serves the `show ... reject-asn` commands from the installed
// config.
//
// A list is an unordered reject set with two arms. A route is rejected when a
// position leaf-list holds an ASN the AS_PATH carries at that position, or when
// a pattern of the regex leaf-list matches the whole path. There is no ordering
// between the arms and no first-match-wins inside either, which is what
// separates the type from as-path-list, whose entries are ordered and carry
// their own accept-or-reject action.
//
// RFC 7454 Section 9: "This loose policy could be combined with filters for
// specific 2-byte or 4-byte AS paths that must not be accepted if advertised by
// the customer, such as upstream transit providers or peer ASNs."
//
// policy.BuildRegistry (internal/component/policy) discovers each list
// instance from the ze:filter marker on the YANG list under the top-level
// policy root.
package filter_path_asn

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var errInvalidBGPConfigJSON = errors.New("filter-path-asn: invalid bgp config JSON")

var logger = slogutil.LazyLogger("bgp.filter.path.asn")

const (
	configRootBGP = "bgp"

	// directionImport is the direction label of an import chain, the one
	// direction whose session names the peer that SENT the route
	// (policyview.Session.SenderKnown, condition.go).
	directionImport = "import"
)

// rejectASNConfig is one installed config: the reject-asn lists keyed by the
// list name an operator wrote, the combined attachment counts across all
// network instances, and per-instance attachment counts keyed by canonical
// network instance ("" for default, VRF name for named instances).
type rejectASNConfig struct {
	lists               map[string]*rejectList
	attachments         map[string]attachment
	instanceAttachments map[string]map[string]attachment
}

// rejectASNParseBase holds the raw delivered policy and per-instance BGP maps
// outside rejectASNConfig so sdk.ConfigTx's reflect.DeepEqual compares only
// parsed lists and attachment counts (edits outside reject-asn stay no-ops).
type rejectASNParseBase struct {
	policyCfg     map[string]any
	bgpByInstance map[string]map[string]any
}

// installedRejectASN holds the installed config. It is replaced whole by
// installRejectASN (Stage 2 and each reload's apply and rollback) so the hot
// path reads it without a lock.
//
// A nil pointer means no delivery has arrived yet, which a show command
// answers as such: it is a state, not an empty list.
//
// Safe for concurrent use. The value it points at MUST NOT be written after
// the Store, because every show command reads it without a lock.
var installedRejectASN atomic.Pointer[rejectASNConfig]

// runFilterPathASN runs the reject-asn filter plugin over the SDK RPC protocol.
// This is the in-process entry point called through InternalPluginRunner.
func runFilterPathASN(conn net.Conn) int {
	p := sdk.NewWithConn("bgp-filter-path-asn", conn)
	defer p.Close() //nolint:errcheck // best-effort cleanup

	newRejectASNConfigTx().Register(p)

	p.OnExecuteCommand(func(_, command string, _ []string, _ string, pipe []sdk.PipeOperation) (string, any, error) {
		return handleCommand(command, pipe)
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		Commands:    commandDecls(),
		WantsConfig: []string{configRootBGP, instanceRootBGP, policy.RootName},
	}); err != nil {
		logger().Error("filter-path-asn plugin failed", "error", err)
		return 1
	}
	return 0
}

// newRejectASNConfigTx is the filter's side of the config transaction:
// Stage 2 installs the parsed config, a reload's verify parses the candidate,
// apply installs it and keeps the replaced one, and rollback installs that
// back. A delivery that does not parse is refused, so a config an operator
// believes is filtering never reaches a session half-applied.
func newRejectASNConfigTx() *sdk.ConfigTx[*rejectASNConfig] {
	var (
		mu      sync.Mutex
		current *rejectASNParseBase
		pending *rejectASNParseBase
	)
	parse := func(sections []sdk.ConfigSection) (*rejectASNConfig, bool, error) {
		mu.Lock()
		base := current
		mu.Unlock()
		cfg, nextBase, present, err := parseRejectASNSectionsWithBase(base, sections)
		if err != nil {
			return nil, false, err
		}
		if present {
			mu.Lock()
			pending = nextBase
			mu.Unlock()
		}
		return cfg, present, nil
	}
	install := func(cfg *rejectASNConfig) error {
		if err := installRejectASN(cfg); err != nil {
			return err
		}
		mu.Lock()
		if cfg == nil {
			current = nil
		} else if pending != nil {
			current = pending
		}
		mu.Unlock()
		return nil
	}
	return sdk.NewConfigTx[*rejectASNConfig](nil, parse, install)
}

func parseRejectASNSectionsWithBase(base *rejectASNParseBase, sections []sdk.ConfigSection) (*rejectASNConfig, *rejectASNParseBase, bool, error) {
	var policyCfg map[string]any
	bgpByInstance := make(map[string]map[string]any)
	if base != nil {
		policyCfg = base.policyCfg
		maps.Copy(bgpByInstance, base.bgpByInstance)
	}
	present := false

	for _, section := range sections {
		switch section.Root {
		case policy.RootName:
			var tree map[string]any
			if err := json.Unmarshal([]byte(section.Data), &tree); err != nil {
				return nil, nil, false, errInvalidBGPConfigJSON
			}
			if inner, ok := tree[policy.RootName].(map[string]any); ok {
				policyCfg = inner
			} else {
				policyCfg = tree
			}
			present = true
		case configRootBGP:
			subtree, ok := configjson.ParseBGPSubtree(section.Data)
			if !ok {
				return nil, nil, false, errInvalidBGPConfigJSON
			}
			bgpByInstance[""] = subtree
			present = true
		case instanceRootBGP:
			subtree, inst, err := parseInstanceBGPSection(section)
			if err != nil {
				return nil, nil, false, err
			}
			if len(subtree) > 0 {
				bgpByInstance[inst] = subtree
			} else {
				delete(bgpByInstance, inst)
			}
			present = true
		}
	}
	if !present {
		return nil, nil, false, nil
	}
	cfg, err := parseRejectASNConfigByInstance(policyCfg, bgpByInstance)
	if err != nil {
		return nil, nil, false, fmt.Errorf("filter-path-asn: %w", err)
	}
	nextBase := &rejectASNParseBase{
		policyCfg:     policyCfg,
		bgpByInstance: bgpByInstance,
	}
	return cfg, nextBase, true, nil
}

func parseInstanceBGPSection(section sdk.ConfigSection) (map[string]any, string, error) {
	if section.NetworkInstance == "" {
		return nil, "", errors.New("filter-path-asn: network instance bgp section: missing network-instance name")
	}
	if section.NetworkInstance == ni.DefaultName {
		return nil, "", fmt.Errorf("filter-path-asn: network instance %s bgp section: default instance belongs at top-level bgp", section.NetworkInstance)
	}
	inst, err := rpc.NormalizeWireNetworkInstance(section.NetworkInstance)
	if err != nil {
		return nil, "", fmt.Errorf("filter-path-asn: %w", err)
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(section.Data), &root); err != nil {
		return nil, inst, errInvalidBGPConfigJSON
	}
	if root == nil {
		return nil, inst, errInvalidBGPConfigJSON
	}
	if len(root) == 0 {
		return nil, inst, nil
	}
	networkMap := configvalue.Section(ni.ConfigRoot, root)
	if networkMap == nil {
		return nil, inst, fmt.Errorf("filter-path-asn: network instance %s bgp section: missing %s container", inst, ni.ConfigRoot)
	}
	entries := configvalue.ListEntries(networkMap[ni.InstanceListKey])
	if len(entries) == 0 {
		return nil, inst, nil
	}
	if len(entries) > 1 {
		return nil, inst, fmt.Errorf("filter-path-asn: network instance %s bgp section: holds %d instances, want 1", inst, len(entries))
	}
	if entries[0].Key != inst {
		return nil, inst, fmt.Errorf("filter-path-asn: network instance %s bgp section: holds instance %q", inst, entries[0].Key)
	}
	rawBGP, present := entries[0].Fields[configRootBGP]
	// refuse-by-default: guards parseRejectASNSectionsWithBase -- an instance entry with no bgp container removes that instance's reject-asn attachments
	if !present {
		return nil, inst, nil
	}
	subtree, ok := rawBGP.(map[string]any)
	if !ok {
		return nil, inst, fmt.Errorf("filter-path-asn: network instance %s bgp section: bgp value holds %T, not an object", inst, rawBGP)
	}
	return subtree, inst, nil
}

// parseRejectASNConfigByInstance reads the lists from the policy root and, only
// when they parse, the attachment counts from each bgp root, so
// `show bgp reject-asn` can never report a peer count against a set of lists
// the plugin refused.
func parseRejectASNConfigByInstance(policyCfg map[string]any, bgpByInstance map[string]map[string]any) (*rejectASNConfig, error) {
	lists, err := parseRejectASNLists(policyCfg)
	if err != nil {
		return nil, err
	}
	total := make(map[string]attachment)
	perInstance := make(map[string]map[string]attachment, len(bgpByInstance))
	for inst, bgpCfg := range bgpByInstance {
		counts := countAttachments(policyCfg, bgpCfg)
		perInstance[inst] = counts
		for name, c := range counts {
			entry := total[name]
			entry.importPeers += c.importPeers
			entry.exportPeers += c.exportPeers
			total[name] = entry
		}
	}
	return &rejectASNConfig{lists: lists, attachments: total, instanceAttachments: perInstance}, nil
}

// installRejectASN makes cfg what every later show reads.
// A rollback of the first apply installs nil, the "no delivery" state. It
// cannot fail.
func installRejectASN(cfg *rejectASNConfig) error {
	installedRejectASN.Store(cfg)
	if cfg != nil {
		logger().Debug("configured", "reject-asn-lists", len(cfg.lists))
	}
	return nil
}

// commandDecls names the commands this plugin serves and states what each
// answer holds (pkg/plugin/rpc/types.go, CommandDecl).
//
// It has two readers and MUST stay one function. init() puts it on the
// registry.Registration, which anything linking the composition root reads
// without starting an engine, and the runner sends it in the Stage 1
// registration message, which a running daemon reads.
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{Name: cmdShowRejectASN},
		{Name: cmdShowRejectASNTransitFree},
	}
}
