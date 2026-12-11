// Design: docs/architecture/bgp/filter-path-asn.md -- the reject-asn filter plugin
// Detail: register_command.go -- the YANG command nodes and the in-core forwarders
// Detail: curated.go -- the annotation table and the transit-free set
// Related: filter_path_asn.go -- the SDK entry point that installs handleCommand
//
// The three `show bgp reject-asn` answers, built in the plugin process.
//
// Each one is structured data and nothing else, so `| json`, `| yaml` and
// `| table` all render it (ai/rules/cli.md). The shapes and the column
// orders those operators read are declared in register_command.go, in the
// process that holds the command registry.
//
// Two of the three answer what an operator CONFIGURED. The third answers what
// the curated table holds, and it is the only way the transit-free set reaches a
// config: Ze ships no list that decides anything, so an operator pastes the
// block this command prints and the config then holds NUMBERS (AC-55).
package filter_path_asn

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	statusDone  = "done"
	statusError = "error"

	cmdShowRejectASN            = "show bgp reject-asn"
	cmdShowRejectASNTransitFree = "show bgp reject-asn known transit-free"
	fixShowRejectASNPipe        = "show bgp reject-asn | limit name <name>"
)

// attachment counts the peers whose effective filter chain names one list, per
// direction.
//
// A list attached to nothing is configured and inert, which reads exactly like a
// list that is working. The counts are what tell those two apart, so they are
// answered rather than left for the operator to derive from the peer blocks.
type attachment struct {
	importPeers int
	exportPeers int
}

// countAttachments counts, for each list name a peer chain references, the peers
// that reference it on import and on export.
//
// A chain reaches a reject-asn list through a policy statement whose rule when
// block names the list, and statementLists maps each such statement to the list
// names it references, so the peer counts for each list. A chain member that
// names no statement counts under its own name (chainLists). The engine
// concatenates the bgp-level, group-level and peer-level chains into the peer's
// effective one (policy.ConcatChains, internal/component/policy/chain.go), so a
// peer counts when the statement appears at any of the three levels, read after
// any prefix (instanceName); a peer reaching one list through several statements
// or levels counts once.
//
// A deactivated chain member is not an attachment: the filter never runs for
// that session, so the list is inert for it, which is what the counts exist to
// show. The plugin's config never carries one (Tree.ToPluginMap emits only
// active leaf-list members), so nothing here has to skip it.
//
// A dynamic group's template counts as one attachment. Its members do not exist
// in the config document (configjson.ForEachPeer), so the template is the only
// thing there is to count, and reporting zero for a listen-range group would say
// the list is attached to nothing.
func countAttachments(policyCfg, bgpCfg map[string]any) map[string]attachment {
	counts := make(map[string]attachment)
	lists := statementLists(policyCfg)

	configjson.ForEachPeer(bgpCfg, func(_ string, peerMap, groupMap map[string]any, _ configjson.PeerOrigin) {
		for name := range chainLists(lists, chainNames(directionImport, bgpCfg, groupMap, peerMap)) {
			entry := counts[name]
			entry.importPeers++
			counts[name] = entry
		}
		for name := range chainLists(lists, chainNames(directionExport, bgpCfg, groupMap, peerMap)) {
			entry := counts[name]
			entry.exportPeers++
			counts[name] = entry
		}
	})
	return counts
}

// statementLists maps each policy statement name to every reject-asn list name
// referenced from any rule's when block in that statement.
func statementLists(policyCfg map[string]any) map[string][]string {
	lists := make(map[string][]string)
	statements, ok := policyCfg[policy.StatementFilterType].(map[string]any)
	if !ok {
		return lists
	}
	for name, body := range statements {
		stmt, ok := body.(map[string]any)
		if !ok {
			continue
		}
		collectRuleRejectASN := func(ruleMap map[string]any) {
			when, ok := ruleMap["when"].(map[string]any)
			if !ok {
				return
			}
			if list, ok := when[filterTypeName].(string); ok && list != "" {
				if !slices.Contains(lists[name], list) {
					lists[name] = append(lists[name], list)
				}
			}
		}
		switch rules := stmt["rule"].(type) {
		case map[string]any:
			for _, raw := range rules {
				if ruleMap, ok := raw.(map[string]any); ok {
					collectRuleRejectASN(ruleMap)
				}
			}
		case []any:
			for _, raw := range rules {
				if ruleMap, ok := raw.(map[string]any); ok {
					collectRuleRejectASN(ruleMap)
				}
			}
		}
	}
	return lists
}

// chainLists maps a chain's instance names through lists, so a policy statement
// stands for every reject-asn list its rules name. It is a set, as chainNames is.
func chainLists(lists map[string][]string, names map[string]bool) map[string]bool {
	out := make(map[string]bool, len(names))
	for name := range names {
		if targets, ok := lists[name]; ok {
			for _, target := range targets {
				out[target] = true
			}
			continue
		}
		out[name] = true
	}
	return out
}

// chainNames returns the instance names one direction's chain holds, over every
// config level that contributes to it. It is a set, so a name written at two
// levels counts the peer once.
func chainNames(direction string, levels ...map[string]any) map[string]bool {
	names := make(map[string]bool)

	for _, level := range levels {
		filterBlock, ok := level["filter"].(map[string]any)
		if !ok {
			continue
		}
		policy, ok := filterBlock[direction].(map[string]any)
		if !ok {
			continue
		}
		for _, ref := range configvalue.LeafList(policy["filters"]) {
			names[instanceName(ref)] = true
		}
	}
	return names
}

// instanceName strips the prefix a chain reference can carry, leaving the name
// that keys a reject-asn list. It is the reading filterInstanceName takes in the
// BGP peer pipeline, over the JSON the plugin boundary delivers.
func instanceName(ref string) string {
	if _, after, found := strings.Cut(ref, ":"); found {
		return after
	}
	return ref
}

// handleCommand answers one command RPC. The command string is the full path the
// YANG node declares, so the switch reads like the command tree. No command
// here takes an argument: the selection arrives as pipe operations, and the
// dispatcher refuses a word left after the path before the RPC is sent.
func handleCommand(command string, pipe []sdk.PipeOperation) (string, any, error) {
	switch command {
	case cmdShowRejectASN:
		return showRejectASN(pipe)
	case cmdShowRejectASNTransitFree:
		return showKnownTransitFree()
	}
	var tb textbuf.Buffer
	tb.Str("unknown command ").Quoted(command)
	return statusError, nil, opererr.New(
		tb.String(),
		"bgp-filter-path-asn does not implement that command",
		cmdShowRejectASN,
	)
}

// showRejectASN answers every configured list (sorted by name) when called bare,
// or one list record when narrowed with `| limit name <name>`.
//
// An unknown name is an error rather than an empty answer: an operator who
// mistyped a list name is asking about something that is not there, and an empty
// entry list would read as a list that holds no ASN. The refusal lists the
// names held. The command declares no leaf and `name` as its default selector
// (registerRejectASNPipeFilters), so the dispatcher rewrites or refuses every
// word typed after it, and this reads only the pipes.
func showRejectASN(pipe []sdk.PipeOperation) (string, any, error) {
	wanted, hasName, err := limitNameFromPipe(pipe)
	if err != nil {
		return statusError, nil, err
	}
	held := installedRejectASN.Load()
	if held == nil {
		return statusError, nil, opererr.New(
			"no config delivery has reached the reject-asn filter yet",
			"the plugin has not received its initial configuration",
			"ze show doctor",
		)
	}

	b := textbuf.Get()
	defer b.Release()

	if hasName {
		list, ok := held.lists[wanted]
		if !ok {
			return statusError, nil, unknownRejectASNListRefusal(wanted, slices.Sorted(maps.Keys(held.lists)))
		}
		appendList(b, list, held.attachments[list.name])
		return statusDone, json.RawMessage(b.String()), nil
	}

	b.Str(`{"lists":[`)
	for i, name := range slices.Sorted(maps.Keys(held.lists)) {
		if i > 0 {
			b.Byte(',')
		}
		appendList(b, held.lists[name], held.attachments[name])
	}
	b.Str(`]}`)
	return statusDone, json.RawMessage(b.String()), nil
}

// limitNameFromPipe extracts a single `| limit name <name>` filter from pipe,
// refusing unknown operations, unknown keys, empty values, or repeated filters.
func limitNameFromPipe(pipe []sdk.PipeOperation) (string, bool, error) {
	var wanted string
	var found bool
	for _, op := range pipe {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			return "", false, opererr.New(
				"show bgp reject-asn: unsupported pipe operation "+op.Name,
				"only limit name is supported on show bgp reject-asn",
				fixShowRejectASNPipe,
			)
		}
		if len(op.Args) != 2 {
			return "", false, opererr.New(
				"show bgp reject-asn: limit requires key and value",
				"provide limit name followed by a reject-asn list name",
				fixShowRejectASNPipe,
			)
		}
		if !strings.EqualFold(op.Args[0], columnName) {
			return "", false, opererr.New(
				"show bgp reject-asn: unknown limit key "+op.Args[0],
				"valid limit keys for show bgp reject-asn: name",
				fixShowRejectASNPipe,
			)
		}
		if found {
			return "", false, opererr.New(
				"show bgp reject-asn: multiple limit name filters are not supported",
				"show bgp reject-asn narrows to one list name at a time",
				fixShowRejectASNPipe,
			)
		}
		wanted = op.Args[1]
		found = true
	}
	return wanted, found, nil
}

// appendList writes one list record.
//
// Every listed ASN appears exactly once, carrying the UNION of the positions its
// blocks named (AC-17, AC-24): the operator wrote blocks, and what the filter
// acts on is the union, so the union is what the answer prints.
//
// The annotation column is written for every ASN, empty for one the curated
// table does not hold (AC-25). Omitting the key would drop the column from the
// rendered table, and guessing a name would put an invention beside an ASN the
// operator has to make a policy decision about.
//
// counts is the list's entry in the attachment counts of the same installed
// config; a list no peer chain names has none, and its zero counts are the
// truth.
func appendList(b *textbuf.Buffer, list *rejectList, counts attachment) {

	b.Str(`{"name":`).Quoted(list.name)
	b.Str(`,"import-peers":`).Int(int64(counts.importPeers))
	b.Str(`,"export-peers":`).Int(int64(counts.exportPeers))

	b.Str(`,"entries":[`)
	for i, asn := range listedASNs(list) {
		if i > 0 {
			b.Byte(',')
		}
		b.Str(`{"asn":`).Uint32(asn)
		b.Str(`,"positions":[`)
		for j, name := range positionNames(list.positions[asn]) {
			if j > 0 {
				b.Byte(',')
			}
			b.Quoted(name)
		}
		b.Str(`],"nth":[`)
		for j, index := range nthIndexes(list, asn) {
			if j > 0 {
				b.Byte(',')
			}
			b.Uint32(uint32(index))
		}
		b.Str(`],"network":`).Quoted(curatedAnnotation(asn)).Byte('}')
	}

	b.Str(`],"patterns":[`)
	for i, pattern := range list.patterns {
		if i > 0 {
			b.Byte(',')
		}
		b.Quoted(pattern.String())
	}
	b.Str(`]}`)
}

// positionNames names the primitive positions a set holds, in path order:
// direct first, origin last. Path order rather than alphabetical, because the
// reader is looking at a place in an AS_PATH.
func positionNames(set positionSet) []string {
	names := make([]string, 0, 3)
	for _, p := range []position{positionDirect, positionTransit, positionOrigin} {
		if set.holds(p) {
			names = append(names, p.String())
		}
	}
	return names
}

// listedASNs names every ASN the list holds, sorted, from BOTH arms that carry
// one. An ASN written only under an `nth` keyword is in the list exactly as much
// as one written under `indirect`, so leaving it out of the answer would show an
// operator a list that is not the list they configured (AC-24).
func listedASNs(list *rejectList) []uint32 {
	asns := make(map[uint32]struct{}, len(list.positions)+len(list.nth))
	for asn := range list.positions {
		asns[asn] = struct{}{}
	}
	for key := range list.nth {
		asns[key.asn] = struct{}{}
	}
	return slices.Sorted(maps.Keys(asns))
}

// nthIndexes names the collapsed positions one ASN is rejected at, sorted. It is
// empty for an ASN no `nth` keyword names, which the answer prints as an empty
// array rather than omitting the key.
func nthIndexes(list *rejectList, asn uint32) []uint8 {
	var indexes []uint8
	for key := range list.nth {
		if key.asn == asn {
			indexes = append(indexes, key.index)
		}
	}
	slices.Sort(indexes)
	return indexes
}

// showKnownTransitFree answers the curated table as a config block an operator
// pastes, and as the same set in structured form.
//
// The block is the point of the command (AC-53). Ze ships no ASN set that
// decides anything, so this is how the well-known transit-free ASNs reach a
// config, and after the paste the config holds numbers that no later edit to the
// table can change (AC-55).
//
// "block" is an array of lines rather than one string with newlines in it, so
// every renderer prints it as lines an operator can select. The comments carry
// the provenance the table cannot otherwise show: no authority publishes this
// set, so the curated date is the only staleness signal there is.
func showKnownTransitFree() (string, any, error) {
	b := textbuf.Get()
	defer b.Release()

	b.Str(`{"curated":`).Quoted(curatedDate)

	b.Str(`,"sources":[`)
	for i, source := range curatedSources {
		if i > 0 {
			b.Byte(',')
		}
		b.Quoted(source)
	}

	b.Str(`],"networks":[`)
	for i, network := range curatedTransitFree {
		if i > 0 {
			b.Byte(',')
		}
		b.Str(`{"asn":`).Uint32(network.asn)
		b.Str(`,"name":`).Quoted(network.name)
		b.Str(`,"contested":`).Bool(network.contested).Byte('}')
	}

	b.Str(`],"block":[`)
	for i, line := range transitFreeBlock() {
		if i > 0 {
			b.Byte(',')
		}
		b.Quoted(line)
	}
	b.Str(`]}`)

	return statusDone, json.RawMessage(b.String()), nil
}

// transitFreeBlock renders the pasteable config block: the provenance as `#`
// comments, then one `indirect [ ... ];` leaf-list line.
//
// The keyword is `indirect` rather than any of the other six, because RFC 7454
// Section 9 asks for the ASNs that must not appear anywhere except as the peer
// itself, which is exactly what `indirect` covers. An operator who wants another
// position changes the one word.
//
// One line for the ASNs rather than one per ASN, because the operator pastes it
// straight under `reject-asn NAME { ... }` and a single line is what a leaf-list
// looks like everywhere else in a ze config.
// TestKnownTransitFreePrintsPasteableBlock feeds the whole block back through the
// config parser, so a format that stops being pasteable is a red test rather than
// an operator's problem.
func transitFreeBlock() []string {
	lines := make([]string, 0, len(curatedSources)+len(curatedTransitFree)+2)

	var head textbuf.Buffer
	lines = append(lines, head.Str("# transit-free ASNs, curated ").Str(curatedDate).String())

	for _, source := range curatedSources {
		var tb textbuf.Buffer
		lines = append(lines, tb.Str("# source: ").Str(source).String())
	}

	// A contested entry says so before the operator pastes it. The dispute is
	// what the curated table records instead of resolving, so hiding it here
	// would put the editorial judgement back (curated.go).
	for _, network := range curatedTransitFree {
		if !network.contested {
			continue
		}
		var note textbuf.Buffer
		lines = append(lines, note.Str("# AS").Uint32(network.asn).
			Str(" is contested: ").Str(network.note).String())
	}

	var block textbuf.Buffer
	block.Str(positionKeyPasteable + " [")
	for _, network := range curatedTransitFree {
		block.Byte(' ').Uint32(network.asn)
	}
	block.Str(" ];")

	return append(lines, block.String())
}

// rejectASNNamesListedMax bounds how many list names a refusal lists.
const rejectASNNamesListedMax = 16

// rejectASNNameEchoMax bounds the refused name a refusal quotes.
const rejectASNNameEchoMax = 64

// unknownRejectASNListRefusal refuses a `| limit name` value no configured
// reject-asn list carries, listing the names held (at most
// rejectASNNamesListedMax) and naming the first as the fix. held is sorted.
func unknownRejectASNListRefusal(wanted string, held []string) error {
	if len(wanted) > rejectASNNameEchoMax {
		wanted = wanted[:rejectASNNameEchoMax]
	}
	var problem, why textbuf.Buffer
	problem.Str("no reject-asn list named ").Quoted(wanted)
	if len(held) == 0 {
		why.Str("No reject-asn list is configured.")
		return opererr.New(problem.String(), why.String(), cmdShowRejectASN)
	}
	why.Str("Configured reject-asn lists are ").Str(strings.Join(held[:min(len(held), rejectASNNamesListedMax)], ", "))
	if len(held) > rejectASNNamesListedMax {
		why.Str(", and ").Int(int64(len(held) - rejectASNNamesListedMax)).Str(" more")
	}
	why.Byte('.')
	return opererr.New(problem.String(), why.String(), cmdShowRejectASN+" | limit name "+held[0])
}
