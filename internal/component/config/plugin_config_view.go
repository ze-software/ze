// Design: docs/architecture/config/transaction-protocol.md -- daemon-only config projection.
// Related: plugin_verify.go -- ExtractConfigSubtree applies the same projection to whole sections.

package config

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/configorder"
)

var daemonConfigSubtrees struct {
	sync.RWMutex
	paths [][]string
}

// RegisterDaemonConfigSubtree excludes a config subtree from plugin delivery.
// The owning component calls it in init with a slash-separated path through
// containers. The corresponding nodes stay in the daemon's canonical config.
func RegisterDaemonConfigSubtree(path string) error {
	parts := SplitPath(path)
	for _, part := range parts {
		if part == "" {
			return fmt.Errorf("empty keyword in daemon config subtree %q", path)
		}
		if strings.ContainsAny(part, "*[] \t\n\r") {
			return fmt.Errorf("invalid daemon config subtree %q", path)
		}
	}
	daemonConfigSubtrees.Lock()
	defer daemonConfigSubtrees.Unlock()
	for _, registered := range daemonConfigSubtrees.paths {
		if slices.Equal(registered, parts) {
			return fmt.Errorf("daemon config subtree %q is already registered", path)
		}
	}
	daemonConfigSubtrees.paths = append(daemonConfigSubtrees.paths, parts)
	return nil
}

// DaemonConfigSubtreePaths returns the owning daemon's direct config claims,
// in the same slash-separated form as the registration. Safe for concurrent use.
func DaemonConfigSubtreePaths() []string {
	daemonConfigSubtrees.RLock()
	defer daemonConfigSubtrees.RUnlock()
	paths := make([]string, 0, len(daemonConfigSubtrees.paths))
	for _, path := range daemonConfigSubtrees.paths {
		paths = append(paths, strings.Join(path, PathSep))
	}
	slices.Sort(paths)
	return paths
}

// PluginConfigMap gives callback consumers the active configuration they can
// read. It shares unchanged branches with the canonical map. The caller MUST
// treat the input and result as immutable.
func PluginConfigMap(source map[string]any) map[string]any {
	visible, _ := omitDaemonConfigSubtrees(source)
	return ActiveConfigMap(visible)
}

// DiffConfigViews preserves the canonical diff for daemon reconciliation and
// computes the plugin diff over the two restricted trees. Keep inactive
// member intent until the wire diff is built so it still selects its owners.
func DiffConfigViews(before, after map[string]any) (canonical, forPlugins *ConfigDiff) {
	canonical = DiffMaps(before, after)
	visibleBefore, beforeChanged := omitDaemonConfigSubtrees(before)
	visibleAfter, afterChanged := omitDaemonConfigSubtrees(after)
	if !beforeChanged && !afterChanged {
		return canonical, canonical
	}
	return canonical, DiffMaps(visibleBefore, visibleAfter)
}

func omitDaemonConfigSubtrees(source map[string]any) (map[string]any, bool) {
	daemonConfigSubtrees.RLock()
	defer daemonConfigSubtrees.RUnlock()
	changed := false
	for _, path := range daemonConfigSubtrees.paths {
		var removed bool
		source, removed = omitDaemonConfigSubtree(source, path)
		changed = changed || removed
	}
	return source, changed
}

// Copy only changed branches. An ancestor emptied by projection carries no
// plugin data, so omit it too.
func omitDaemonConfigSubtree(source map[string]any, path []string) (map[string]any, bool) {
	name := path[0]
	value, present := source[name]
	if !present {
		return source, false
	}
	var projectedChild map[string]any
	if len(path) > 1 {
		child, ok := value.(map[string]any)
		if !ok {
			return source, false
		}
		var changed bool
		projectedChild, changed = omitDaemonConfigSubtree(child, path[1:])
		if !changed {
			return source, false
		}
	}
	result := maps.Clone(source)
	if len(projectedChild) == 0 {
		delete(result, name)
		delete(result, configorder.OrderKey(name))
	} else {
		result[name] = projectedChild
	}
	return result, true
}
