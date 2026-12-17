// Design: docs/architecture/api/commands.md — per-command declarations: protocol providers
// Related: protocol_provider.go — the provider registry this answer reads
// Related: pipe_partition.go — the partition reads the line's operation set here
// Related: value_kind.go — JudgeKeyValue judges a key by the same set
// Related: completer.go — Tab offers the same set
// Related: pipe_operations.go — help lists each provider's operations
//
// provider_merge.go answers ONE question for every reader of a command's pipe
// operations: what may follow a pipe on a line of the command, given the
// protocol provider the line selects. The partition, the key judgment, the
// completer and help all read it, so none of them reads the command's own set
// by its path where a provider can apply.

package command

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// providerSelectorKey is the `| limit` key whose value selects a protocol
// provider on a command its owner opened to providers.
const providerSelectorKey = "protocol"

// providerFamilyKey is the `| limit` key a provider's supported families
// narrow.
const providerFamilyKey = "family"

// PipeSourceProvider is an operation a protocol provider adds to the command:
// a line reaches it only when it selects that provider's protocol.
const PipeSourceProvider = "provider"

// lineOperations is what may follow a pipe on one line of a command: the
// command's own operation set, found on path, merged with the keys and views
// of the provider the line selects. selected is false on a line that selects
// no provider (provider is then the zero value), and found is false for a
// command that declares no operation set.
type lineOperations struct {
	set      pipeFilterSet
	path     string
	found    bool
	provider ProtocolProvider
	selected bool
}

// operationsForProtocol answers the operation set a line of command reads when
// it selects protocol, "" for none: the one answer keyed by (command, selected
// protocol). A protocol no provider of the command answers for selects nothing,
// so the line reads the command's own set.
//
// Safe for concurrent use.
func operationsForProtocol(command, protocol string) lineOperations {
	set, path, found := pipeFilterRegistry.lookupPath(command)
	return mergedOperations(set, path, found, protocol)
}

// mergedOperations answers set, the command's own set found on path, merged
// with the provider of protocol on path, when there is one.
func mergedOperations(set pipeFilterSet, path string, found bool, protocol string) lineOperations {
	line := lineOperations{set: set, path: path, found: found}
	// refuse-by-default: guards operationsForProtocol -- a line that names no protocol, or one no provider of the command answers for, reads the command's own set.
	if protocol == "" {
		return line
	}
	provider, held := ProtocolProviderFor(path, protocol)
	if !held {
		return line
	}
	line.set = mergeProvider(set, provider)
	line.found = true
	line.provider = provider
	line.selected = true
	return line
}

// mergeProvider answers a new set holding set's operations and provider's: its
// keys and their kinds join the command's `| limit`, and its views join the
// command's operations. set itself is never written: a path holds one set, its
// owner's.
func mergeProvider(set pipeFilterSet, provider ProtocolProvider) pipeFilterSet {
	merged := pipeFilterSet{
		filters: make([]PipeFilter, 0, len(set.filters)+len(provider.Views)+1),
		byName:  make(map[string]PipeFilter, len(set.filters)+len(provider.Views)+1),
	}
	limitAt := -1
	for i := range set.filters {
		filter := clonePipeFilter(set.filters[i])
		if filter.Name == pipeNameLimit {
			limitAt = len(merged.filters)
		}
		merged.filters = append(merged.filters, filter)
	}
	if len(provider.Keys) > 0 {
		if limitAt < 0 {
			limitAt = len(merged.filters)
			merged.filters = append(merged.filters, PipeFilter{Name: pipeNameLimit, Argument: ArgText})
		}
		limit := &merged.filters[limitAt]
		if limit.KeyKinds == nil {
			limit.KeyKinds = make(map[string]string, len(provider.Keys))
		}
		for _, key := range provider.Keys {
			limit.Keys = append(limit.Keys, key.Key)
			limit.KeyKinds[key.Key] = key.Kind
		}
	}
	for i := range provider.Views {
		merged.filters = append(merged.filters, clonePipeFilter(provider.Views[i]))
	}
	for i := range merged.filters {
		merged.byName[merged.filters[i].Name] = merged.filters[i]
	}
	return merged
}

// filters answers an owned copy of the line's operations, sorted by name, the
// order every published list of a command's operations takes.
func (l *lineOperations) filters() []PipeFilter {
	if len(l.set.filters) == 0 {
		return nil
	}
	out := make([]PipeFilter, len(l.set.filters))
	for i := range l.set.filters {
		out[i] = clonePipeFilter(l.set.filters[i])
	}
	return sortedPipeFilters(out)
}

// readLineOperations answers the operation set a line reads: set, the
// command's own found on path, merged with the provider the line selects.
// words is the command part, ops the expanded chain. On a command open to
// providers the line selects a protocol by the one word its default selector
// rewrites to `| limit protocol <p>` (typedProtocol), or by a
// `| limit protocol <p>` stage. refusal is "" or the operator error of a line
// that names two protocols one of which a provider answers for
// (twoProtocolsRefusal), or that holds an operation or a key only another
// provider declares (lineOperations.ownerRefusal).
func readLineOperations(set pipeFilterSet, path string, words []string, ops []pipeOp) (line lineOperations, refusal string) {
	line = lineOperations{set: set, path: path, found: true}
	// refuse-by-default: guards partitionPipeChainWith -- a command its owner did not open to providers reads its own set, exactly as before providers existed.
	if !isProviderPath(path) {
		return line, ""
	}
	protocols, named := lineProtocols(path, words, ops)
	// refuse-by-default: guards partitionPipeChainWith -- a command part holding a word past the command that selects no protocol (a child command inheriting the set) is no line of the command itself, so no provider answers it.
	if !named {
		return line, ""
	}
	if len(protocols) > 1 {
		return line, twoProtocolsRefusal(path, protocols)
	}
	if len(protocols) == 1 {
		line = mergedOperations(set, path, true, protocols[0])
	}
	refusal = line.ownerRefusal(ops)
	return line, refusal
}

// lineProtocols answers every protocol the line names, distinct, in the order
// typed: the word after the command its default selector rewrites to
// `| limit protocol <p>`, then each `| limit protocol <p>` stage. named is
// false when the command part holds a word past path that selects no
// protocol, or does not lead with path's words: the line is not one of the
// command itself.
func lineProtocols(path string, words []string, ops []pipeOp) (protocols []string, named bool) {
	pathWords := strings.Fields(path)
	if len(words) < len(pathWords) {
		return nil, false
	}
	for i, word := range pathWords {
		if !strings.EqualFold(words[i], word) {
			return nil, false
		}
	}
	tail := words[len(pathWords):]
	if len(tail) > 1 {
		return nil, false
	}
	if len(tail) == 1 {
		protocol, typed := typedProtocol(path, tail[0])
		if !typed {
			return nil, false
		}
		protocols = append(protocols, protocol)
	}
	for _, op := range ops {
		if op.kind != pipeUnknown {
			continue
		}
		if !isProtocolStage(op.words) {
			continue
		}
		if !slices.Contains(protocols, op.words[2]) {
			protocols = append(protocols, op.words[2])
		}
	}
	return protocols, true
}

// typedProtocol answers the protocol word selects when it is the one word
// typed after path: a word that is no child command and no view of path, and
// that path's default selector rewrites to `| limit protocol <p>`.
func typedProtocol(path, word string) (string, bool) {
	lowered := strings.ToLower(word)
	if commandPathRecorded(path + " " + lowered) {
		return "", false
	}
	if _, view := commandViewNamed(path, lowered); view {
		return "", false
	}
	selector, declared := DefaultSelectorForCommand(path)
	if !declared {
		return "", false
	}
	stage, _, accepted := selectorStage(path, selector, word)
	if !accepted {
		return "", false
	}
	if !isProtocolStage(stage) {
		return "", false
	}
	return stage[2], true
}

// isProtocolStage reports whether words, one pipe stage, is
// `limit protocol <p>`.
func isProtocolStage(words []string) bool {
	if len(words) != 3 {
		return false
	}
	if !strings.EqualFold(words[0], pipeNameLimit) {
		return false
	}
	return strings.EqualFold(words[1], providerSelectorKey)
}

// twoProtocolsRefusal refuses a line naming two or more protocols, at least
// one of which a provider of path answers for: one provider answers a line.
// The why names the line of each protocol and the line of no protocol, and
// the fix is the command's help (commandHelpFix). It answers "" when no named protocol
// has a provider, since the command's own handler then answers the line.
func twoProtocolsRefusal(path string, protocols []string) string {
	provided := false
	for _, protocol := range protocols {
		if _, held := ProtocolProviderFor(path, protocol); held {
			provided = true
			break
		}
	}
	if !provided {
		return ""
	}
	sorted := slices.Sorted(slices.Values(protocols))
	var problem, why textbuf.Buffer
	problem.Str("the line selects the protocols ").Join(sorted, " and ").Str(" of ").Str(path)
	why.Str("one protocol provider answers a line of ").Str(path).Str("; type ")
	for i, protocol := range sorted {
		if i > 0 {
			why.Str(", ")
		}
		why.Str(providerLine(path, protocol))
	}
	why.Str(" for one protocol, or ").Str(path).Str(" with no protocol selected")
	return opererr.New(redact.Command(problem.String()), redact.Command(why.String()), commandHelpFix(path)).Error()
}

// ownerRefusal answers the refusal of the first operation of ops, or the first
// `| limit` key, that the line's operation set lacks and another provider of
// the command declares, naming each owner; "" when there is none, so the
// partition's own refusals (an unknown operation, an unknown key) judge the
// rest.
func (l *lineOperations) ownerRefusal(ops []pipeOp) string {
	for _, op := range ops {
		if op.kind != pipeUnknown {
			continue
		}
		if len(op.words) == 0 {
			continue
		}
		subject, owners := l.owners(op)
		if len(owners) > 0 {
			return l.ownerRefused(subject, owners, ops)
		}
	}
	return ""
}

// owners answers what op names that the line's set lacks (a view, or a key of
// `| limit`) and, sorted by protocol, each provider of the command other than
// the selected one that declares it.
func (l *lineOperations) owners(op pipeOp) (subject string, owners []string) {
	name := strings.ToLower(op.words[0])
	filter, declared := l.set.byName[name]
	if name == pipeNameLimit && len(op.words) >= 2 {
		key := strings.ToLower(op.words[1])
		if declared && slices.Contains(filter.Keys, key) {
			return "", nil
		}
		return "the | limit key " + key, l.otherProviders(func(provider *ProtocolProvider) bool {
			return slices.ContainsFunc(provider.Keys, func(held ProviderKey) bool { return held.Key == key })
		})
	}
	if declared {
		return "", nil
	}
	return "the view " + name, l.otherProviders(func(provider *ProtocolProvider) bool {
		return slices.ContainsFunc(provider.Views, func(view PipeFilter) bool { return view.Name == name })
	})
}

// otherProviders answers, sorted, the protocol of each provider of the
// command, the selected one excepted, that declares what declares reports.
func (l *lineOperations) otherProviders(declares func(provider *ProtocolProvider) bool) []string {
	var owners []string
	providers := ProtocolProviders()
	for i := range providers {
		provider := &providers[i]
		if provider.Command != l.path {
			continue
		}
		if l.selected && provider.Protocol == l.provider.Protocol {
			continue
		}
		if declares(provider) {
			owners = append(owners, provider.Protocol)
		}
	}
	return owners
}

// ownerRefused renders the refusal of subject, which only the providers owners
// declare: the problem names them, the why says a provider's operations join
// the command only on a line that selects it, and the fix is the operator's
// line with that protocol selected when one owner declares it; with several,
// the why names the line of each and the fix is the command's help
// (commandHelpFix: one fix, the candidates in the why).
func (l *lineOperations) ownerRefused(subject string, owners []string, ops []pipeOp) string {
	var problem, why textbuf.Buffer
	problem.Str(subject).Str(" of ").Str(l.path).Str(" belongs to the protocol")
	if len(owners) > 1 {
		problem.Byte('s')
	}
	problem.Byte(' ').Join(owners, " and ").Str(", which the line does not select")
	why.Str("a protocol provider's keys and views join ").Str(l.path).
		Str(" only on a line that selects its protocol with | limit ").Str(providerSelectorKey)
	if len(owners) == 1 {
		return opererr.New(problem.String(), why.String(), providerFixLine(l.path, owners[0], ops)).Error()
	}
	why.Str("; the line of each protocol: ")
	for i, owner := range owners {
		if i > 0 {
			why.Str(", then ")
		}
		why.Str(providerFixLine(l.path, owner, ops))
	}
	return opererr.New(problem.String(), why.String(), commandHelpFix(l.path)).Error()
}

// providerFixLine answers the operator's line with protocol selected: path's
// line of protocol (providerLine), then every operation of ops but its
// `| limit protocol` stages, as typed. It repeats the operator's values, so it
// is masked as every echo of a line is (redact.Command).
func providerFixLine(path, protocol string, ops []pipeOp) string {
	var line textbuf.Buffer
	line.Str(providerLine(path, protocol))
	for _, op := range ops {
		if isProtocolStage(op.words) {
			continue
		}
		writeChainOp(&line, op)
	}
	return redact.Command(line.String())
}

// providerLine answers the line of path that selects protocol: `<path> <p>`
// when path's default selector rewrites that word to `| limit protocol <p>`,
// else the pipe form `<path> | limit protocol <p>`.
func providerLine(path, protocol string) string {
	var line textbuf.Buffer
	line.Str(path)
	writeProtocolSelection(&line, path, protocol)
	return line.String()
}

// writeProtocolSelection writes what selects protocol after path's words:
// ` <p>` when path's default selector rewrites that word to
// `| limit protocol <p>`, else the stage ` | limit protocol <p>`.
func writeProtocolSelection(tb *textbuf.Buffer, path, protocol string) {
	if selected, typed := typedProtocol(path, protocol); typed {
		if selected == protocol {
			tb.Byte(' ').Str(protocol)
			return
		}
	}
	tb.Str(" | ").Str(pipeNameLimit).Byte(' ').Str(providerSelectorKey).Byte(' ').Str(protocol)
}

// protocolFirstLine answers line, read for path, with its `| limit protocol
// <p>` stage moved first among the stages, on a command its owner opened to
// providers, and moved true when it moved anything. Every `| limit` stage
// narrows the command's data before any view (the 2026-12-12 row of
// docs/architecture/api/commands.md), so the move changes no answer; it gives
// authorization one prefix to match whatever order the operator typed the
// `| limit` stages in. The stage moves only past `| limit` stages: one typed
// after a view, an alias or another operation is the late-operation refusal's
// to judge, and a line with two protocol stages the two-protocols refusal's.
// The moved line holds its protocol stage first, so reading it again moves
// nothing: the answer is idempotent.
func protocolFirstLine(path string, line *DispatchLine) (text string, moved bool) {
	// A line of fewer than two stages holds nothing to move: answered before any
	// registry is read, so an unpiped line costs nothing here.
	if len(line.chain) < 2 {
		return "", false
	}
	// refuse-by-default: guards readDispatchLine -- a command no owner opened to providers keeps the stages in the order typed, its line answered byte for byte.
	if !isProviderPath(path) {
		return "", false
	}
	at := -1
	for i, stage := range line.chain {
		if isProtocolStage(stage) {
			if at >= 0 {
				return "", false
			}
			at = i
			continue
		}
		if at < 0 {
			if len(stage) == 0 {
				return "", false
			}
			if !strings.EqualFold(stage[0], pipeNameLimit) {
				return "", false
			}
		}
	}
	if at <= 0 {
		return "", false
	}
	var tb textbuf.Buffer
	writeLineWords(&tb, line.words)
	writePipeStage(&tb, line.chain[at])
	for i, stage := range line.chain {
		if i == at {
			continue
		}
		writePipeStage(&tb, stage)
	}
	return tb.String(), true
}

// commandHelpFix answers `show command help "<path>"`, the fix of a refusal
// with several candidate lines: the help lists each provider's keys and views
// under its protocol (providerOperationEntries).
func commandHelpFix(path string) string {
	var fix textbuf.Buffer
	return fix.Str(`show command help "`).Str(path).Byte('"').String()
}

// familyRefusal refuses value, which the `| limit family` key's own kind
// accepted, when the line selects a provider that declares supported families
// and value is none of them; nil otherwise. A provider that declares no family
// narrows nothing. The why names the supported families; the fix is the line
// of the one supported family (familyLine), or, with several, the command's
// help, the why naming the line of each (commandHelpFix).
func (l *lineOperations) familyRefusal(fixHead, key, value string) *opererr.Error {
	if !l.selected {
		return nil
	}
	if key != providerFamilyKey {
		return nil
	}
	families := l.provider.Families
	if len(families) == 0 {
		return nil
	}
	if slices.Contains(families, value) {
		return nil
	}
	var problem, why textbuf.Buffer
	problem.Str("the protocol ").Str(l.provider.Protocol).Str(" of ").Str(l.path).
		Str(" does not answer the family ").Quoted(echoValue(value))
	why.Str("the protocol provider ").Str(l.provider.Protocol).Str(" answers the families ").Join(families, ", ")
	if len(families) == 1 {
		return opererr.New(problem.String(), why.String(), l.familyLine(fixHead, families[0]))
	}
	why.Str("; the line of each: ")
	for i, family := range families {
		if i > 0 {
			why.Str(", then ")
		}
		why.Str(l.familyLine(fixHead, family))
	}
	return opererr.New(problem.String(), why.String(), commandHelpFix(l.path))
}

// familyLine answers fixHead, the command and the stages typed before the
// family stage, as the head of a fix (fixLineHead), then
// `| limit family <family>`.
func (l *lineOperations) familyLine(fixHead, family string) string {
	var line textbuf.Buffer
	line.Str(l.fixLineHead(fixHead)).Str(" | ").Str(pipeNameLimit).Byte(' ').Str(providerFamilyKey).Byte(' ').Str(family)
	return redact.Command(line.String())
}

// fixLineHead answers fixHead, the command and the stages typed before a
// judged `| limit`, as every fix of a refusal of that `| limit` starts. On a
// line that selects a protocol provider it is the line of that protocol
// (providerLine), `show rib bgp` where the command's default selector takes
// the protocol's name as its one word, then the operations the partition of
// fixHead hands the command less any `| limit protocol`, so the fix types the
// provider's line in one spelling whichever of the two the operator typed,
// as the owner refusal's fix does. Every stage typed before a judged
// `| limit` is one the command declares, or that `| limit` would have been
// refused as typed late, so the declared operations are those stages. On a
// line that selects no provider it is fixHead unchanged.
func (l *lineOperations) fixLineHead(fixHead string) string {
	// refuse-by-default: guards judgeKeyValue -- a line that selects no provider has no protocol line to write, so its fix starts with the command and stages as typed.
	if !l.selected {
		return fixHead
	}
	var line textbuf.Buffer
	line.Str(providerLine(l.path, l.provider.Protocol))
	command, ops := parsePipeChain(fixHead)
	for _, operation := range partitionPipeChain(command, ops).declared {
		stage := append([]string{operation.Name}, operation.Args...)
		if isProtocolStage(stage) {
			continue
		}
		writePipeStage(&line, stage)
	}
	return line.String()
}

// providerOperationEntries answers, for help, the operations each provider of
// command adds, grouped under its protocol, protocols sorted: its `| limit`
// keys as one entry, then each of its views. Each entry names its protocol and
// the source PipeSourceProvider, since a line reaches it only by selecting
// that protocol.
func providerOperationEntries(command string) []PipeOperationEntry {
	path := normalizeCommand(command)
	var entries []PipeOperationEntry
	providers := ProtocolProviders()
	for i := range providers {
		provider := &providers[i]
		if provider.Command != path {
			continue
		}
		if len(provider.Keys) > 0 {
			keys := make([]string, 0, len(provider.Keys))
			for _, key := range provider.Keys {
				keys = append(keys, key.Key)
			}
			var description textbuf.Buffer
			description.Str("Keys the protocol ").Str(provider.Protocol).Str(" adds to | limit")
			entries = append(entries, PipeOperationEntry{
				Name: pipeNameLimit, Source: PipeSourceProvider, Protocol: provider.Protocol,
				Argument: ArgText.String(), Keys: keys, Available: PipeAvailableAlways,
				Description: description.String(),
			})
		}
		for v := range provider.Views {
			view := &provider.Views[v]
			entries = append(entries, PipeOperationEntry{
				Name: view.Name, Source: PipeSourceProvider, Protocol: provider.Protocol,
				Argument: view.Argument.String(), Available: PipeAvailableAlways, Description: view.Description,
			})
		}
	}
	return entries
}
