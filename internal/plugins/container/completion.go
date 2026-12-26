// Design: docs/architecture/container/runtime.md -- daemon-side completion of configured container instance names
// Related: internal/plugins/addressgroup/completion.go -- reference daemon-side completion pattern

package container

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configvalue"
)

const helpContainerInstance = "Configured container instance"

// completeContainerName offers configured container instance names from the
// daemon's running config tree under container/instance.
// Safe for concurrent use.
func completeContainerName(s plugindispatch.Runtime, completed []string) []plugindispatch.Completion {
	if len(completed) > 0 {
		if len(completed) != 1 {
			return nil
		}
		if completed[0] != leafName {
			return nil
		}
	}
	var tree map[string]any
	if acc, ok := s.(interface{ ReactorAny() any }); ok {
		tree = configTreeFromAccessor(acc)
	}
	if tree == nil {
		tree = runningDaemonConfigTree()
	}
	return containerCandidatesFromTree(tree)
}

func runningDaemonConfigTree() map[string]any {
	ps := registry.GetPluginServer()
	if ps == nil {
		return nil
	}
	return configTreeFromAccessor(ps)
}

func configTreeFromAccessor(accessor interface{ ReactorAny() any }) map[string]any {
	if accessor == nil {
		return nil
	}
	reactor, ok := accessor.ReactorAny().(interface{ GetConfigTree() map[string]any })
	// refuse-by-default: guards completeContainerName -- inactive daemon yields empty completion list
	if !ok {
		return nil
	}
	return config.ActiveConfigMap(reactor.GetConfigTree())
}

func containerCandidatesFromTree(tree map[string]any) []plugindispatch.Completion {
	if tree == nil {
		return nil
	}
	body := configvalue.Section(configRoot, tree)
	entries := configvalue.ListEntries(body[listInstance])
	if len(entries) == 0 {
		return nil
	}
	out := make([]plugindispatch.Completion, 0, len(entries))
	for _, entry := range entries {
		out = append(out, plugindispatch.Completion{
			Value:     entry.Key,
			ShortHelp: helpContainerInstance,
		})
	}
	slices.SortFunc(out, func(a, b plugindispatch.Completion) int {
		return strings.Compare(a.Value, b.Value)
	})
	return out
}
