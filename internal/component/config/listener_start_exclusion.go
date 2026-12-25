// Design: docs/architecture/config/yang-config-design.md -- service and definition blocks in startup validation
// Overview: service_blocks.go -- excludeInvalidServiceBlocks calls settleListenerEntries after each pass

package config

import (
	"fmt"
	"strings"
)

// settleListenerEntries completes the removal of listener entries at a start.
// It marks each removed entry with the service it belongs to
// (ExcludedBlock.ListenerOf). When a service lost its last entry, it removes the
// service too, and one record of the service replaces the records below it, with
// every cause. An empty list would open the default address, which nobody wrote.
//
// A service whose list sits in a shared container (RegisterServiceChildren)
// keeps the records of its entries: the rest of that container still serves.
func settleListenerEntries(tree *Tree, excluded []ExcludedBlock) ([]ExcludedBlock, error) {
	entries := false
	for i := range excluded {
		if strings.HasSuffix(excluded[i].Path, "]") {
			entries = true
			break
		}
	}
	if !entries {
		return excluded, nil
	}
	schema, err := YANGSchema()
	if err != nil {
		return nil, fmt.Errorf("find the listener lists: %w", err)
	}
	for _, svc := range DiscoverListenerServices(schema) {
		if !svc.ServerList {
			continue
		}
		if !markListenerEntries(svc, excluded) {
			continue
		}
		path := JoinPath(svc.Containers...)
		container := tree.GetContainerPath(path)
		if container == nil {
			continue // the service is gone, and its record says why
		}
		if len(container.GetListOrdered(svc.ListName)) > 0 {
			continue
		}
		service, registered := matchServiceBlock(path)
		if !registered {
			continue
		}
		if len(service.children) > 0 {
			continue
		}
		if !tree.RemovePath(service.path) {
			return nil, fmt.Errorf("remove %s, which has no listener left", service.path)
		}
		excluded = excludeWholeService(service, excluded)
	}
	return excluded, nil
}

// markListenerEntries records svc on each record of one of its listener
// entries, and reports whether there is one.
func markListenerEntries(svc ListenerService, excluded []ExcludedBlock) bool {
	found := false
	list := listenerListPath(svc)
	for i := range excluded {
		rest, below := strings.CutPrefix(excluded[i].Path, list)
		if !below {
			continue
		}
		_, after, isEntry := cutBracketKey(rest)
		if !isEntry {
			continue
		}
		if after != "" {
			continue
		}
		excluded[i].ListenerOf = JoinPath(svc.Containers...)
		found = true
	}
	return found
}

// excludeWholeService answers excluded with one record of service in the place
// of every record at or below it. The record carries each of their causes.
func excludeWholeService(service serviceBlock, excluded []ExcludedBlock) []ExcludedBlock {
	kept := make([]ExcludedBlock, 0, len(excluded))
	var causes []error
	for i := range excluded {
		if !blockRemovesPath(service, excluded[i].Path) {
			kept = append(kept, excluded[i])
			continue
		}
		causes = append(causes, singleCauses(excluded[i].Cause)...)
	}
	block := ExcludedBlock{
		Path:    service.path,
		Service: service.service,
		Cause:   joinExclusionCauses(causes),
	}
	if definition, only := soleLeftOutDefinition(causes); only {
		block.LeftOut = definition
	}
	return append(kept, block)
}

// singleCauses splits a cause that joinExclusionCauses joined. A second join
// around it would hide the single causes from the report of the block.
func singleCauses(cause error) []error {
	if joined, ok := cause.(interface{ Unwrap() []error }); ok { //nolint:errorlint // Split only the loader's own join, never evidence inside a validator's refusal.
		return joined.Unwrap()
	}
	return []error{cause}
}
