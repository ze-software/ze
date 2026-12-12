// Design: docs/architecture/core-design.md -- service block registration for start-time isolation
// Related: loader.go -- LoadConfigForStart drops invalid registered blocks
// Related: tree_validators.go -- validators attach to a block or list entry

package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const serviceBlockWildcardSuffix = "[*]"

// ExcludedBlock records one block LoadConfigForStart dropped from memory.
// A service that names an excluded definition retains the original refusal.
type ExcludedBlock struct {
	Path       string         // concrete tree path removed, e.g. "environment/web" or "bus/hub/server[main]"
	Service    string         // human name, including the key for a list entry
	Cause      error          // the validation refusal that excluded the block
	Definition bool           // this block defines a name for other blocks
	Key        string         // the definition's entry key
	LeftOut    *ExcludedBlock // the definition whose exclusion caused this one
}

type serviceBlock struct {
	path       string
	prefix     string
	wildcard   bool
	service    string
	definition bool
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
// wildcard ending in "[*]" (e.g. "bus/hub/server[*]"). Any leading "/" is
// stripped before storing. service is the human-readable service name reported
// in ExcludedBlock.Service. Safe for concurrent use.
func RegisterServiceBlock(path, service string) error {
	return registerBlock(path, service, false)
}

// RegisterDefinitionBlock declares a list entry that other blocks can name.
// Callers MUST register during init with a list path ending in "[*]".
// Safe for concurrent use.
func RegisterDefinitionBlock(path, service string) error {
	return registerBlock(path, service, true)
}

func entryBlockPrefix(path string) (string, error) {
	prefix, wildcard := strings.CutSuffix(path, serviceBlockWildcardSuffix)
	if !wildcard {
		return "", fmt.Errorf("block %q requires a list path ending in [*]", path)
	}
	for segment := range strings.SplitSeq(prefix, PathSep) {
		if segment == "" {
			return "", fmt.Errorf("block %q requires a list name below its parent", path)
		}
		if strings.ContainsAny(segment, "[]*") {
			return "", fmt.Errorf("block %q allows only one terminal wildcard", path)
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

func registerBlock(path, service string, definition bool) error {
	normalized := strings.TrimLeft(path, PathSep)
	if normalized == "" {
		return errors.New("service block registration requires a non-empty path")
	}
	if strings.TrimSpace(service) == "" {
		return fmt.Errorf("service block %q registration requires a non-empty service name", normalized)
	}

	wildcard := strings.HasSuffix(normalized, serviceBlockWildcardSuffix)
	prefix := normalized
	if needsList := wildcard || definition; needsList {
		var err error
		prefix, err = entryBlockPrefix(normalized)
		if err != nil {
			return err
		}
	}

	serviceBlocks.Lock()
	defer serviceBlocks.Unlock()
	for _, existing := range serviceBlocks.entries {
		if existing.path == normalized {
			return fmt.Errorf("service block %q is already registered", normalized)
		}
	}
	serviceBlocks.entries = append(serviceBlocks.entries, serviceBlock{
		path:       normalized,
		prefix:     prefix,
		wildcard:   wildcard,
		service:    service,
		definition: definition,
	})
	return nil
}

// MatchServiceBlock resolves errPath against all service and definition blocks and
// returns the longest matching concrete tree path and service name.
//
// A fixed registration matches errPath exactly or at a "/" or "[" boundary.
// A wildcard registration "prefix[*]" matches "prefix[key]" or
// "prefix[key]/..." and returns concretePath "prefix[key]" with service
// "<reg.service> <key>".
func MatchServiceBlock(errPath string) (concretePath, service string, matched bool) {
	normalized := strings.TrimLeft(errPath, PathSep)
	if normalized == "" {
		return "", "", false
	}

	serviceBlocks.RLock()
	defer serviceBlocks.RUnlock()

	bestLen := -1
	bestWildcard := false
	for _, reg := range serviceBlocks.entries {
		candPath, candService, ok := matchOneServiceBlock(normalized, reg)
		if !ok {
			continue
		}
		if len(candPath) > bestLen {
			bestLen = len(candPath)
			bestWildcard = reg.wildcard
			concretePath = candPath
			service = candService
			matched = true
			continue
		}
		if len(candPath) == bestLen {
			if !reg.wildcard && bestWildcard {
				bestWildcard = false
				concretePath = candPath
				service = candService
				matched = true
			}
		}
	}
	return concretePath, service, matched
}

func matchOneServiceBlock(errPath string, reg serviceBlock) (concretePath, service string, matched bool) {
	if reg.wildcard {
		return matchWildcardServiceBlock(errPath, reg)
	}
	if errPath == reg.path {
		return reg.path, reg.service, true
	}
	if !strings.HasPrefix(errPath, reg.path) {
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
	if !strings.HasPrefix(errPath, reg.prefix) {
		return "", "", false
	}
	rest := errPath[len(reg.prefix):]
	if rest == "" {
		return "", "", false
	}
	if rest[0] != '[' {
		return "", "", false
	}
	closeIdx := strings.IndexByte(rest[1:], ']')
	if closeIdx <= 0 {
		return "", "", false
	}
	key := rest[1 : 1+closeIdx]
	after := rest[2+closeIdx:]
	if after != "" {
		if after[0] != '/' {
			return "", "", false
		}
	}
	var pathBuf textbuf.Buffer
	concretePath = pathBuf.Str(reg.prefix).Byte('[').Str(key).Byte(']').String()
	var svcBuf textbuf.Buffer
	service = svcBuf.Str(reg.service).Byte(' ').Str(key).String()
	return concretePath, service, true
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
	path    string
	service string
	causes  []error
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

// A refused definition key can contain path delimiters. Exclude those entries
// by the concrete keys the tree validator saw before the schema walk builds
// paths for their members. The next pass checks all remaining sections.
func validateStartSections(tree *Tree, failures []treeValidatorFailure, definitions excludedDefinitions) ([]SectionValidationError, error) {
	for _, failure := range failures {
		prefix, _, _ := strings.Cut(failure.blockPath, "[")
		if _, ok := definitionBlock(prefix); ok {
			return nil, nil
		}
	}
	return validateCustomSectionsSchema(tree, definitions.lookup)
}

// excludeInvalidServiceBlocks validates tree for daemon startup. Every failure
// scoped to a registered block (or a scoped original-tree validator)
// removes only that concrete block from tree and records it in ExcludedBlock.
// Any unscoped failure, a block whose path cannot be removed, or a tree that
// still fails after maxPrunePasses returns the original strict validation error.
func excludeInvalidServiceBlocks(tree *Tree) ([]ExcludedBlock, error) {
	var excluded []ExcludedBlock
	var originalErr error
	definitions := make(excludedDefinitions)

	for pass := 0; pass <= maxPrunePasses; pass++ {
		treeFailures := validateOriginalTreeAll(tree)
		sectionFailures, err := validateStartSections(tree, treeFailures, definitions)
		if err != nil {
			return nil, err
		}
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
			return nil, originalErr
		}

		for _, entry := range pending {
			block := ExcludedBlock{
				Path:    entry.path,
				Service: entry.service,
				Cause:   joinExclusionCauses(entry.causes),
			}
			if cause, ok := errors.AsType[*leftOutDefinition](block.Cause); ok {
				block.LeftOut = cause.block
			}
			if !definitions.remove(tree, &block) {
				return nil, originalErr
			}
			excluded = append(excluded, block)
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

func groupScopedFailures(treeFailures []treeValidatorFailure, sectionFailures []SectionValidationError) ([]*pendingExclusion, bool) {
	byPath := make(map[string]*pendingExclusion)
	add := func(blockPath, service string, cause error) {
		if existing, ok := byPath[blockPath]; ok {
			existing.causes = append(existing.causes, cause)
			return
		}
		byPath[blockPath] = &pendingExclusion{
			path:    blockPath,
			service: service,
			causes:  []error{cause},
		}
	}

	for _, f := range treeFailures {
		if f.blockPath == "" {
			return nil, false
		}
		service := f.name
		if _, matchedService, matched := MatchServiceBlock(f.blockPath); matched {
			service = matchedService
		}
		add(f.blockPath, service, f.err)
	}

	for _, ve := range sectionFailures {
		concretePath, service, matched := MatchServiceBlock(ve.Err.Path)
		if !matched {
			return nil, false
		}
		// A sensitive error can contain the raw value even when its message
		// has been redacted. Never retain the original cause in that case.
		add(concretePath, service, exclusionCause(concretePath, ve))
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
		}
	}
	return errors.New(ve.Message())
}

// The shortest matching prefix subsumes all deeper failures. A definition
// is one entry, so no part of its key can identify a second block.
func excludedAncestor(path string, pending map[string]*pendingExclusion) *pendingExclusion {
	for i, ch := range path {
		if ch != '/' && ch != '[' {
			continue
		}
		if parent := pending[path[:i]]; parent != nil {
			return parent
		}
		if ch == '[' {
			if _, ok := definitionBlock(path[:i]); ok {
				break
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
