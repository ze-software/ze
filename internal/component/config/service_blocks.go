// Design: docs/architecture/config/yang-config-design.md -- service and definition blocks in startup validation
// Design: docs/architecture/core-design.md -- Plugin failure decisions
// Related: loader.go -- LoadConfigForStart drops invalid registered blocks
// Related: tree_validators.go -- validators attach to a block or list entry

package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const serviceBlockWildcardSuffix = "[*]"

// ExcludedBlock records one block LoadConfigForStart dropped from memory, or
// one it kept there although validation refuses it (KeptEffect).
// A service that names an excluded definition retains the original refusal.
type ExcludedBlock struct {
	// KeptEffect says what a block that stays in the tree does until it is
	// corrected (RegisterClosedBlock). It is empty for a block the tree lost.
	KeptEffect string
	// ListenerOf is the block of the service, such as "environment/ssh", when
	// this block is one entry of its listener list. It is empty for every other
	// block.
	ListenerOf string

	Path       string         // concrete block path, or the shared container for a set of children
	Service    string         // human name, including the key for a list entry
	Cause      error          // the validation refusal that excluded the block
	Definition bool           // this block defines a name for other blocks
	Key        string         // the definition's entry key
	LeftOut    *ExcludedBlock // the definition whose exclusion caused this one
}

type serviceBlock struct {
	path          string
	prefix        string
	wildcardParts []string
	wildcard      bool
	leaf          string // fixed leaf name below a list entry (closed blocks only)
	service       string
	definition    bool
	children      []string
	keptEffect    string // not empty for a block that stays in the tree
}

var serviceBlocks struct {
	sync.RWMutex
	entries []serviceBlock
}

// RegisterServiceBlock registers a service configuration block that
// LoadConfigForStart may drop from the in-memory tree when validation fails
// beneath it. Callers MUST register during init.
//
// path names either a fixed subtree (e.g. "environment/web") or a list-entry
// wildcard ending in "[*]" (e.g. "bus/hub/server[*]" or
// "bgp/group[*]/peer[*]"). Any leading "/" is stripped before storing.
// service is the human-readable service name reported in ExcludedBlock.Service.
// Safe for concurrent use.
func RegisterServiceBlock(path, service string) error {
	return registerBlock(serviceBlock{path: path, service: service})
}

// RegisterClosedBlock registers a block whose reader refuses whatever it cannot
// decide, so that dropping the block would permit more than keeping it. When
// validation fails beneath it, LoadConfigForStart leaves the block in the tree
// and records an ExcludedBlock whose KeptEffect is effect: one clause that says
// what the block does until it is corrected. Every other loader refuses the
// configuration. path is a fixed subtree, a list entry ending in "[*]", or a
// fixed path below a list entry ("prefix[*]/<leaf>" or
// "prefix[*]/<sub...>/<leaf>"). Callers MUST register during init.
// Safe for concurrent use.
func RegisterClosedBlock(path, service, effect string) error {
	if strings.TrimSpace(effect) == "" {
		return fmt.Errorf("closed block %q registration requires the effect of keeping it", path)
	}
	return registerBlock(serviceBlock{path: path, service: service, keptEffect: effect})
}

// RegisterServiceChildren declares one service under a shared container.
// A startup refusal under a named child removes every named child present
// and reports the container path. Register during init. Safe for concurrent use.
func RegisterServiceChildren(path, service string, children ...string) error {
	if len(children) == 0 {
		return fmt.Errorf("service block %q requires at least one child", path)
	}
	for segment := range strings.SplitSeq(strings.TrimLeft(path, PathSep), PathSep) {
		if !blockChildName(segment) {
			return fmt.Errorf("service block %q requires a fixed container path", path)
		}
	}
	for i, name := range children {
		if !blockChildName(name) {
			return fmt.Errorf("service block %q requires an immediate child name, got %q", path, name)
		}
		if slices.Contains(children[:i], name) {
			return fmt.Errorf("service block %q repeats child %q", path, name)
		}
	}
	return registerBlock(serviceBlock{path: path, service: service, children: slices.Clone(children)})
}

func blockChildName(name string) bool {
	if name == "" {
		return false
	}
	return !strings.ContainsAny(name, "/[]* \t\r\n")
}

// RegisterDefinitionBlock declares a list entry that other blocks can name.
// Callers MUST register during init with a list path ending in "[*]".
// Safe for concurrent use.
func RegisterDefinitionBlock(path, service string) error {
	return registerBlock(serviceBlock{path: path, service: service, definition: true})
}

func entryBlockPrefix(path string, allowNested bool) (string, error) {
	prefix, wildcard := strings.CutSuffix(path, serviceBlockWildcardSuffix)
	if !wildcard {
		return "", fmt.Errorf("block %q requires a list path ending in [*]", path)
	}
	segments := strings.Split(path, PathSep)
	for i, segment := range segments {
		if segment == "" {
			return "", fmt.Errorf("block %q requires a list name below its parent", path)
		}
		isLast := i == len(segments)-1
		name, hasWildcard := strings.CutSuffix(segment, serviceBlockWildcardSuffix)
		if hasWildcard {
			if !isLast {
				if !allowNested {
					return "", fmt.Errorf("block %q allows only one terminal wildcard", path)
				}
			}
			if name == "" {
				return "", fmt.Errorf("block %q requires a list name below its parent", path)
			}
			if strings.ContainsAny(name, "[]*") {
				return "", fmt.Errorf("block %q allows only [*] wildcards", path)
			}
			continue
		}
		if strings.ContainsAny(segment, "[]*") {
			return "", fmt.Errorf("block %q allows only [*] wildcards", path)
		}
	}
	return prefix, nil
}

func entryBlockList(tree *Tree, prefix string) (*Tree, string) {
	parent, name, nested := strings.CutLast(prefix, PathSep)
	if !nested {
		return tree, prefix
	}
	return tree.GetContainerPath(parent), name
}

func parseClosedBlockPath(normalized string) (prefix string, wildcardParts []string, leaf string, wildcard bool, err error) {
	last := strings.LastIndex(normalized, serviceBlockWildcardSuffix)
	if last < 0 {
		if strings.ContainsAny(normalized, "[]*") {
			return "", nil, "", false, fmt.Errorf("closed block %q allows only [*] wildcards", normalized)
		}
		return normalized, nil, "", false, nil
	}
	listPart := normalized[:last+len(serviceBlockWildcardSuffix)]
	after := normalized[last+len(serviceBlockWildcardSuffix):]
	prefix, err = entryBlockPrefix(listPart, true)
	if err != nil {
		return "", nil, "", false, err
	}
	parts := strings.Split(listPart, serviceBlockWildcardSuffix)
	wildcardParts = parts[:len(parts)-1]
	if after == "" {
		return prefix, wildcardParts, "", true, nil
	}
	leafPart, ok := strings.CutPrefix(after, PathSep)
	if !ok {
		return "", nil, "", false, fmt.Errorf("closed block %q requires a fixed path below [*]", normalized)
	}
	if leafPart == "" {
		return "", nil, "", false, fmt.Errorf("closed block %q requires a fixed path below [*]", normalized)
	}
	for seg := range strings.SplitSeq(leafPart, PathSep) {
		if !blockChildName(seg) {
			return "", nil, "", false, fmt.Errorf("closed block %q requires fixed path segments below [*]", normalized)
		}
	}
	return prefix, wildcardParts, leafPart, true, nil
}

// registerBlock stores block, whose caller sets the path as registered, the
// service and the kind of block it is. The path facts are worked out here.
func registerBlock(block serviceBlock) error {
	normalized := strings.TrimLeft(block.path, PathSep)
	if normalized == "" {
		return errors.New("service block registration requires a non-empty path")
	}
	if strings.TrimSpace(block.service) == "" {
		return fmt.Errorf("service block %q registration requires a non-empty service name", normalized)
	}

	block.path, block.prefix = normalized, normalized
	block.wildcard = strings.HasSuffix(normalized, serviceBlockWildcardSuffix)
	hasWildcardChars := strings.ContainsAny(normalized, "[]*")
	if block.keptEffect != "" && hasWildcardChars {
		var err error
		block.prefix, block.wildcardParts, block.leaf, block.wildcard, err = parseClosedBlockPath(normalized)
		if err != nil {
			return err
		}
	} else if block.definition || block.wildcard || hasWildcardChars {
		var err error
		block.prefix, err = entryBlockPrefix(normalized, !block.definition)
		if err != nil {
			return err
		}
		if block.wildcard {
			parts := strings.Split(normalized, serviceBlockWildcardSuffix)
			block.wildcardParts = parts[:len(parts)-1]
		}
	}

	serviceBlocks.Lock()
	defer serviceBlocks.Unlock()
	for _, existing := range serviceBlocks.entries {
		if existing.path == normalized {
			return fmt.Errorf("service block %q is already registered", normalized)
		}
	}
	serviceBlocks.entries = append(serviceBlocks.entries, block)
	return nil
}

// MatchServiceBlock resolves errPath against all service and definition blocks and
// returns the longest matching concrete tree path and service name.
//
// A fixed registration matches errPath exactly or at a "/" or "[" boundary.
// A children block matches its container and descendants of named children.
// A wildcard registration "prefix[*]" matches "prefix[key]" or
// "prefix[key]/..." and returns concretePath "prefix[key]" with service
// "<reg.service> <key>". Nested wildcards such as "bgp/group[*]/peer[*]" match
// each keyed segment and return the full concrete path naming every matched key
// with service "<reg.service> <key1> <key2>...".
func MatchServiceBlock(errPath string) (concretePath, service string, matched bool) {
	block, ok := matchServiceBlock(errPath)
	return block.path, block.service, ok
}

// ServiceBlockRemoves reports whether a startup refusal at errPath matches a
// registered block whose exclusion also removes targetPath from the in-memory
// tree. Safe for concurrent use.
func ServiceBlockRemoves(errPath, targetPath string) bool {
	normalizedTarget := strings.TrimLeft(targetPath, PathSep)
	if normalizedTarget == "" {
		return false
	}
	block, matched := matchServiceBlock(errPath)
	if !matched {
		return false
	}
	return blockRemovesPath(block, normalizedTarget)
}

func blockRemovesPath(block serviceBlock, targetPath string) bool {
	if block.keptEffect != "" {
		return false
	}
	if !strings.HasPrefix(targetPath, block.path) {
		return false
	}
	suffix := targetPath[len(block.path):]
	if len(block.children) > 0 {
		return coversChild(block.children, suffix)
	}
	if suffix == "" {
		return true
	}
	if suffix[0] == '/' {
		return true
	}
	if block.wildcard {
		return false
	}
	return suffix[0] == '['
}

func matchServiceBlock(errPath string) (serviceBlock, bool) {
	normalized := strings.TrimLeft(errPath, PathSep)
	if normalized == "" {
		return serviceBlock{}, false
	}

	serviceBlocks.RLock()
	defer serviceBlocks.RUnlock()

	var best serviceBlock
	for _, reg := range serviceBlocks.entries {
		candPath, candService, ok := matchOneServiceBlock(normalized, reg)
		if !ok {
			continue
		}
		if len(candPath) < len(best.path) {
			continue
		}
		if len(candPath) == len(best.path) {
			if !best.wildcard {
				continue
			}
			if reg.wildcard {
				continue
			}
		}
		best = reg
		best.path = candPath
		best.service = candService
	}
	return best, best.path != ""
}

// Both matching and merging failures must respect the same child boundary.
func coversChild(children []string, suffix string) bool {
	if len(children) == 0 {
		return true
	}
	rest, ok := strings.CutPrefix(suffix, PathSep)
	if !ok {
		return false
	}
	if end := strings.IndexAny(rest, "/["); end >= 0 {
		rest = rest[:end]
	}
	return slices.Contains(children, rest)
}

func matchOneServiceBlock(errPath string, reg serviceBlock) (concretePath, service string, matched bool) {
	if reg.wildcard {
		if reg.leaf != "" {
			concrete, _, ok := matchOneClosedLeaf(errPath, reg)
			if !ok {
				return "", "", false
			}
			return concrete.path, concrete.service, true
		}
		return matchWildcardServiceBlock(errPath, reg)
	}
	if errPath == reg.path {
		return reg.path, reg.service, true
	}
	if !strings.HasPrefix(errPath, reg.path) {
		return "", "", false
	}
	if !coversChild(reg.children, errPath[len(reg.path):]) {
		return "", "", false
	}
	next := errPath[len(reg.path)]
	if next == '/' {
		return reg.path, reg.service, true
	}
	if next == '[' {
		return reg.path, reg.service, true
	}
	return "", "", false
}

func matchWildcardServiceBlock(errPath string, reg serviceBlock) (concretePath, service string, matched bool) {
	if len(reg.wildcardParts) == 0 {
		return "", "", false
	}
	rest := errPath
	var pathBuf textbuf.Buffer
	var svcBuf textbuf.Buffer
	svcBuf.Str(reg.service)
	for _, part := range reg.wildcardParts {
		if !strings.HasPrefix(rest, part) {
			return "", "", false
		}
		key, after, ok := cutBracketKey(rest[len(part):])
		if !ok {
			return "", "", false
		}
		pathBuf.Str(part).Byte('[').Str(key).Byte(']')
		svcBuf.Byte(' ').Str(key)
		rest = after
	}
	if rest != "" {
		if rest[0] != '/' {
			return "", "", false
		}
	}
	return pathBuf.String(), svcBuf.String(), true
}

// cutBracketKey extracts a non-empty "[key]" prefix from s, tracking nested
// bracket depth so keys containing slashes or colons (CIDR prefixes, IPv6
// addresses) stay intact.
func cutBracketKey(s string) (key, after string, ok bool) {
	if len(s) < 3 {
		return "", "", false
	}
	if s[0] != '[' {
		return "", "", false
	}
	depth := 0
	for i := range len(s) {
		switch s[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				if i == 1 {
					return "", "", false
				}
				return s[1:i], s[i+1:], true
			}
		}
	}
	return "", "", false
}

// snapshotServiceBlocks saves the current service block registry and returns a
// function that restores it, so unit tests never leak registrations.
func snapshotServiceBlocks() func() {
	serviceBlocks.Lock()
	saved := slices.Clone(serviceBlocks.entries)
	serviceBlocks.Unlock()
	return func() {
		serviceBlocks.Lock()
		serviceBlocks.entries = saved
		serviceBlocks.Unlock()
	}
}

const maxPrunePasses = 16

type pendingExclusion struct {
	serviceBlock
	causes []error
}

func (p *pendingExclusion) remove(tree *Tree, block *ExcludedBlock, definitions excludedDefinitions) bool {
	if len(p.children) == 0 {
		return definitions.remove(tree, block)
	}
	removed := false
	for _, child := range p.children {
		if tree.RemovePath(AppendPath(p.path, child)) {
			removed = true
		}
	}
	return removed
}

// Keep the identity beside the error. Two definitions can have the same
// refusal, and a source can look up more than one definition for a leaf.
type leftOutDefinition struct {
	block *ExcludedBlock
}

func (e *leftOutDefinition) Error() string {
	var tb textbuf.Buffer
	return tb.Str("this start left out the ").Str(e.block.Service).Str(": ").Str(e.block.Cause.Error()).String()
}

func (e *leftOutDefinition) Unwrap() error { return e.block.Cause }

// LeftOutBlock returns the excluded definition that caused err when err wraps
// a left-out definition refusal from LoadConfigForStart.
func LeftOutBlock(err error) (*ExcludedBlock, bool) {
	if cause, ok := errors.AsType[*leftOutDefinition](err); ok {
		return cause.block, true
	}
	return nil, false
}

type definitionID struct {
	list string
	key  string
}

type excludedDefinitions map[definitionID]*ExcludedBlock

func (defs excludedDefinitions) lookup(path []string) error {
	if len(path) < 2 {
		return nil
	}
	last := len(path) - 1
	id := definitionID{list: JoinPath(path[:last]...), key: path[last]}
	if block := defs[id]; block != nil {
		return &leftOutDefinition{block: block}
	}
	return nil
}

// A definition key can itself contain brackets or slashes, especially
// when the refusal is about that key. Remove it as data, never as a path.
func (defs excludedDefinitions) remove(tree *Tree, block *ExcludedBlock) bool {
	prefix, rest, entry := strings.Cut(block.Path, "[")
	if !entry {
		return tree.RemovePath(block.Path)
	}
	reg, ok := definitionBlock(prefix)
	if !ok {
		return tree.RemovePath(block.Path)
	}
	parent, list := entryBlockList(tree, prefix)
	if parent == nil {
		return false
	}
	key, closed := strings.CutSuffix(rest, "]")
	if !closed {
		return false
	}
	if parent.RemoveListEntry(list, key) == nil {
		return false
	}
	block.Definition = true
	block.Key = key
	block.Service = reg.service + " " + key
	defs[definitionID{list: prefix, key: key}] = block
	return true
}

func definitionBlock(prefix string) (serviceBlock, bool) {
	serviceBlocks.RLock()
	defer serviceBlocks.RUnlock()
	for _, reg := range serviceBlocks.entries {
		if !reg.definition {
			continue
		}
		if reg.prefix == prefix {
			return reg, true
		}
	}
	return serviceBlock{}, false
}

func matchOneClosedLeaf(errPath string, reg serviceBlock) (concrete serviceBlock, owner string, matched bool) {
	if len(reg.wildcardParts) == 0 {
		return serviceBlock{}, "", false
	}
	if reg.leaf == "" {
		return serviceBlock{}, "", false
	}
	// Single-level lists cut the outer prefix+"[" and suffix+"]/"+leaf so keys
	// containing '/', '[', or ']' stay intact.
	if len(reg.wildcardParts) == 1 {
		prefix := reg.wildcardParts[0] + "["
		suffix := "]/" + reg.leaf
		if !strings.HasPrefix(errPath, prefix) {
			return serviceBlock{}, "", false
		}
		if !strings.HasSuffix(errPath, suffix) {
			return serviceBlock{}, "", false
		}
		if len(errPath) <= len(prefix)+len(suffix) {
			return serviceBlock{}, "", false
		}
		key := errPath[len(prefix) : len(errPath)-len(suffix)]
		owner = reg.wildcardParts[0] + "[" + key + "]"
		concrete = reg
		concrete.path = errPath
		concrete.service = reg.service + " " + key
		return concrete, owner, true
	}
	rest := errPath
	var pathBuf textbuf.Buffer
	var svcBuf textbuf.Buffer
	svcBuf.Str(reg.service)
	for _, part := range reg.wildcardParts {
		if !strings.HasPrefix(rest, part) {
			return serviceBlock{}, "", false
		}
		key, after, ok := cutBracketKey(rest[len(part):])
		if !ok {
			return serviceBlock{}, "", false
		}
		pathBuf.Str(part).Byte('[').Str(key).Byte(']')
		svcBuf.Byte(' ').Str(key)
		rest = after
	}
	if rest != PathSep+reg.leaf {
		return serviceBlock{}, "", false
	}
	owner = pathBuf.String()
	concrete = reg
	concrete.path = owner + PathSep + reg.leaf
	concrete.service = svcBuf.String()
	return concrete, owner, true
}

func matchClosedLeaf(errPath string) (concrete serviceBlock, owner string, matched bool) {
	normalized := strings.TrimLeft(errPath, PathSep)
	if normalized == "" {
		return serviceBlock{}, "", false
	}
	serviceBlocks.RLock()
	defer serviceBlocks.RUnlock()
	for _, reg := range serviceBlocks.entries {
		if reg.keptEffect == "" {
			continue
		}
		if reg.leaf == "" {
			continue
		}
		cand, candOwner, ok := matchOneClosedLeaf(normalized, reg)
		if !ok {
			continue
		}
		if !matched || len(cand.path) > len(concrete.path) {
			concrete = cand
			owner = candOwner
			matched = true
		}
	}
	return concrete, owner, matched
}

func closedLeafOwner(path string) (owner string, ok bool) {
	_, owner, ok = matchClosedLeaf(path)
	return owner, ok
}

// closedList answers the closed block registered for the entries of the list at
// prefix. Closed leaf registrations below a list entry are excluded.
func closedList(prefix string) (serviceBlock, bool) {
	serviceBlocks.RLock()
	defer serviceBlocks.RUnlock()
	for _, reg := range serviceBlocks.entries {
		if reg.keptEffect == "" {
			continue
		}
		if !reg.wildcard {
			continue
		}
		if reg.leaf != "" {
			continue
		}
		if reg.prefix == prefix {
			return reg, true
		}
	}
	return serviceBlock{}, false
}

// matchTreeFailure answers the block a failure of a tree validator belongs to.
// For a closed leaf below a list entry or an entry of a closed list, the
// operator's key can hold slashes or brackets, so the outer delimiters bound
// the key directly rather than splitting it as a path.
func matchTreeFailure(blockPath string) (serviceBlock, bool) {
	if block, _, ok := matchClosedLeaf(blockPath); ok {
		return block, true
	}
	prefix, rest, entry := strings.Cut(blockPath, "[")
	if !entry {
		return matchServiceBlock(blockPath)
	}
	block, closed := closedList(prefix)
	if !closed {
		return matchServiceBlock(blockPath)
	}
	key, whole := strings.CutSuffix(rest, "]")
	if !whole {
		return matchServiceBlock(blockPath)
	}
	block.path = blockPath
	block.service += " " + key
	return block, true
}

// A refused definition key can contain path delimiters. Exclude those entries
// by the concrete keys the tree validator saw before the schema walk builds
// paths for their members. A kept failure under a closed block stays in the
// tree and never hides other sections.
func validateStartSections(tree *Tree, failures []treeValidatorFailure, definitions excludedDefinitions) ([]SectionValidationError, error) {
	for _, failure := range failures {
		if block, ok := matchTreeFailure(failure.blockPath); ok && block.keptEffect != "" {
			continue
		}
		prefix, _, _ := strings.Cut(failure.blockPath, "[")
		if _, ok := definitionBlock(prefix); ok {
			return nil, nil
		}
	}
	return validateCustomSectionsSchema(tree, definitions.lookup)
}

// keptBlocks holds the concrete path of each closed block this start recorded.
// Such a block stays in the tree, so every later pass finds its failures again.
type keptBlocks map[string]bool

// holds reports whether block, matched for a failure, is already recorded.
func (kept keptBlocks) holds(block serviceBlock, matched bool) bool {
	if !matched {
		return false
	}
	return kept[block.path]
}

// unreported answers the failures that belong to no block already recorded. An
// external plugin's failure is never a block's, so it always stays.
func (kept keptBlocks) unreported(tree []treeValidatorFailure, sections []SectionValidationError) ([]treeValidatorFailure, []SectionValidationError) {
	if len(kept) == 0 {
		return tree, sections
	}
	tree = slices.DeleteFunc(tree, func(failure treeValidatorFailure) bool {
		return kept.holds(matchTreeFailure(failure.blockPath))
	})
	sections = slices.DeleteFunc(sections, func(failure SectionValidationError) bool {
		if failure.Err.ExternalEndpoint != "" {
			return false
		}
		return kept.holds(matchServiceBlock(failure.Err.Path))
	})
	return tree, sections
}

// excludeInvalidServiceBlocks validates tree for daemon startup. Every failure
// scoped to a registered block (or a scoped original-tree validator)
// removes only that concrete block from tree and records it in ExcludedBlock.
// A closed block is recorded and stays in tree (RegisterClosedBlock).
// Any unscoped failure, a block whose path cannot be removed, or a tree that
// still fails after maxPrunePasses returns the original strict validation error.
func excludeInvalidServiceBlocks(tree *Tree) ([]ExcludedBlock, error) {
	var excluded []ExcludedBlock
	var originalErr error
	definitions := make(excludedDefinitions)
	kept := make(keptBlocks)

	for pass := 0; pass <= maxPrunePasses; pass++ {
		treeFailures := validateOriginalTreeAll(tree)
		sectionFailures, err := validateStartSections(tree, treeFailures, definitions)
		if err != nil {
			return nil, err
		}
		treeFailures, sectionFailures = kept.unreported(treeFailures, sectionFailures)
		if len(treeFailures) == 0 {
			if len(sectionFailures) == 0 {
				return excluded, nil
			}
		}
		if originalErr == nil {
			originalErr = strictValidationError(treeFailures, sectionFailures)
		}
		if pass == maxPrunePasses {
			return nil, originalErr
		}

		pending, scoped := groupScopedFailures(treeFailures, sectionFailures)
		if !scoped {
			if refusal, external := externalStartupRefusal(treeFailures, sectionFailures); external {
				return nil, refusal
			}
			if unscopedErr := unscopedValidationError(treeFailures, sectionFailures); unscopedErr != nil {
				return nil, unscopedErr
			}
			return nil, originalErr
		}

		for _, entry := range pending {
			block := ExcludedBlock{
				Path:    entry.path,
				Service: entry.service,
				Cause:   joinExclusionCauses(entry.causes),
			}
			if def, ok := soleLeftOutDefinition(entry.causes); ok {
				block.LeftOut = def
			}
			if entry.keptEffect != "" {
				block.KeptEffect = entry.keptEffect
				kept[entry.path] = true
				excluded = append(excluded, block)
				continue
			}
			if !entry.remove(tree, &block, definitions) {
				return nil, originalErr
			}
			// If an earlier pass kept a closed leaf inside this now-removed
			// block (AC-31), merge its cause into the removed block's single
			// report and drop the kept-leaf report.
			for i := len(excluded) - 1; i >= 0; i-- {
				prev := excluded[i]
				if prev.KeptEffect == "" {
					continue
				}
				owner, isLeaf := closedLeafOwner(prev.Path)
				removedByEntry := (isLeaf && owner == block.Path) ||
					(!isLeaf && blockRemovesPath(serviceBlock{
						path:     block.Path,
						wildcard: entry.wildcard,
						children: entry.children,
					}, prev.Path))
				if !removedByEntry {
					continue
				}
				block.Cause = joinExclusionCauses([]error{block.Cause, prev.Cause})
				excluded = slices.Delete(excluded, i, i+1)
			}
			excluded = append(excluded, block)
		}
		excluded, err = settleListenerEntries(tree, excluded)
		if err != nil {
			return nil, err
		}
	}
	return nil, originalErr
}

func strictValidationError(treeFailures []treeValidatorFailure, sectionFailures []SectionValidationError) error {
	if len(treeFailures) > 0 {
		return fmt.Errorf("%w: %w", ErrCustomValidation, treeFailures[0].err)
	}
	return joinSectionRefusals(sectionFailures)
}

// unscopedValidationError returns the failure(s) that caused
// groupScopedFailures to return scoped=false so a kept closed leaf earlier in
// treeFailures never masks the unregistered error that actually refused start.
func unscopedValidationError(treeFailures []treeValidatorFailure, sectionFailures []SectionValidationError) error {
	for _, f := range treeFailures {
		if f.blockPath == "" {
			return fmt.Errorf("%w: %w", ErrCustomValidation, f.err)
		}
	}
	var unscoped []SectionValidationError
	for _, ve := range sectionFailures {
		if ve.Err.ExternalEndpoint != "" {
			unscoped = append(unscoped, ve)
			continue
		}
		if _, matched := matchServiceBlock(ve.Err.Path); !matched {
			unscoped = append(unscoped, ve)
		}
	}
	if len(unscoped) > 0 {
		return joinSectionRefusals(unscoped)
	}
	return nil
}

func groupScopedFailures(treeFailures []treeValidatorFailure, sectionFailures []SectionValidationError) ([]*pendingExclusion, bool) {
	byPath := make(map[string]*pendingExclusion)
	add := func(block serviceBlock, cause error) {
		if existing, ok := byPath[block.path]; ok {
			existing.causes = append(existing.causes, cause)
			return
		}
		byPath[block.path] = &pendingExclusion{
			serviceBlock: block,
			causes:       []error{cause},
		}
	}

	for _, f := range treeFailures {
		if f.blockPath == "" {
			return nil, false
		}
		block, matched := matchTreeFailure(f.blockPath)
		if !matched {
			block.service = f.name
		}
		// An ordinary scoped validator names the exact subtree to remove.
		// Named children instead share a single exclusion and report, and a
		// closed block is recorded under its own path, because nothing is removed.
		if len(block.children) == 0 {
			if block.keptEffect == "" {
				block.path = f.blockPath
			}
		}
		add(block, f.err)
	}

	for _, ve := range sectionFailures {
		// An external plugin's failure belongs to that endpoint, never to a
		// compiled-in service block whose path prefix happens to enclose it.
		if ve.Err.ExternalEndpoint != "" {
			return nil, false
		}
		block, matched := matchServiceBlock(ve.Err.Path)
		if !matched {
			return nil, false
		}
		// A sensitive error can contain the raw value even when its message
		// has been redacted. Never retain the original cause in that case.
		add(block, exclusionCause(block.path, ve))
	}

	paths := make([]string, 0, len(byPath))
	for p := range byPath {
		paths = append(paths, p)
	}
	slices.Sort(paths)

	kept := make([]*pendingExclusion, 0, len(paths))
	for _, path := range paths {
		entry := byPath[path]
		if parent := excludedAncestor(path, byPath); parent != nil {
			parent.causes = append(parent.causes, entry.causes...)
			continue
		}
		kept = append(kept, entry)
	}
	return kept, true
}

func exclusionCause(path string, ve SectionValidationError) error {
	if !ve.Sensitive {
		if cause := ve.Err.Unwrap(); cause != nil {
			if _, ok := errors.AsType[*leftOutDefinition](cause); ok {
				return fmt.Errorf("%s names %s: %w", ve.Err.Path, ve.Err.Got, cause)
			}
			prefix, _, _ := strings.Cut(path, "[")
			if _, ok := definitionBlock(prefix); ok {
				return cause
			}
			// Keep the validator's public fields for doctor. Its underlying
			// error can contain details intended only for the validator.
			if refusal, ok := errors.AsType[*opererr.Error](cause); ok {
				return opererr.New(refusal.Problem(), refusal.Why(), refusal.Fix())
			}
		}
	}
	return errors.New(ve.Message())
}

// The shortest matching prefix subsumes all deeper failures, including a
// failing keyed parent such as bgp/group[g] subsuming bgp/group[g]/peer[p].
// Bracket depth is tracked so slashes inside CIDR keys are never mistaken for
// path boundaries. A definition is one entry, and so is an entry of a closed
// list, so no part of its key can identify a second block.
func excludedAncestor(path string, pending map[string]*pendingExclusion) *pendingExclusion {
	if owner, isLeaf := closedLeafOwner(path); isLeaf {
		if parent := pending[owner]; parent != nil && parent.keptEffect == "" {
			return parent
		}
	}
	depth := 0
	for i := range len(path) {
		switch path[i] {
		case '[':
			if depth == 0 {
				if parent := pending[path[:i]]; parent != nil {
					if !parent.wildcard {
						if coversChild(parent.children, path[i:]) {
							return parent
						}
					}
				}
				if _, ok := definitionBlock(path[:i]); ok {
					return nil
				}
				if _, ok := closedList(path[:i]); ok {
					return nil
				}
			}
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				if parent := pending[path[:i]]; parent != nil {
					if coversChild(parent.children, path[i:]) {
						return parent
					}
				}
			}
		}
	}
	return nil
}

func joinExclusionCauses(causes []error) error {
	if len(causes) == 1 {
		return causes[0]
	}
	return errors.Join(causes...)
}

// soleLeftOutDefinition returns the left-out definition only when every cause
// of the excluded block traces to that single definition. Any independent
// sibling cause or second definition returns false so the startup report keeps
// every cause rather than hiding siblings behind one definition refusal.
func soleLeftOutDefinition(causes []error) (*ExcludedBlock, bool) {
	var sole *ExcludedBlock
	for _, cause := range causes {
		leftOut, ok := errors.AsType[*leftOutDefinition](cause)
		if !ok {
			return nil, false
		}
		if sole == nil {
			sole = leftOut.block
			continue
		}
		if sole != leftOut.block {
			return nil, false
		}
	}
	if sole == nil {
		return nil, false
	}
	return sole, true
}

// externalStartupRefusal builds the startup refusal when a pass carries at
// least one external endpoint failure, preserving every blocking failure in
// that pass (unscoped tree failures, external endpoint failures, and unscoped
// compiled-in section failures) rather than falling back to an earlier pass's
// definition error or hiding simultaneous blocking failures.
func externalStartupRefusal(treeFailures []treeValidatorFailure, sectionFailures []SectionValidationError) (error, bool) {
	hasExternal := false
	for _, ve := range sectionFailures {
		if ve.Err.ExternalEndpoint != "" {
			hasExternal = true
			break
		}
	}
	if !hasExternal {
		return nil, false
	}
	var parts []error
	for _, f := range treeFailures {
		if f.blockPath == "" {
			parts = append(parts, f.err)
		}
	}
	for _, ve := range sectionFailures {
		if ve.Err.ExternalEndpoint != "" {
			parts = append(parts, errors.New(ve.Message()))
			continue
		}
		if _, matched := matchServiceBlock(ve.Err.Path); !matched {
			parts = append(parts, errors.New(ve.Message()))
		}
	}
	return fmt.Errorf("%w:\n%w", ErrCustomValidation, errors.Join(parts...)), true
}
