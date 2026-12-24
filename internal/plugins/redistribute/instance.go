// Design: docs/guide/redistribution.md -- import rules of a network instance
// Related: config.go -- sectionRules, which reads the section of each instance
// Related: register.go -- init, which declares instanceRoot and the need for it

package redistribute

import (
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configtext"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

const (
	// instanceRoot is the `redistribute` block of a network instance, as a declared
	// root. The engine makes one section for each instance that has one.
	instanceRoot = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + registry.AnyEntry + "/" + configRoot
	// instancePlugin owns the list of network instances. It carries the need that
	// loads this plugin when only an instance has a `redistribute` block.
	instancePlugin = "network-instance"
)

// registerInstanceNeed makes a `redistribute` block of a network instance load this
// plugin. A declared root that crosses a list loads nothing by itself.
func registerInstanceNeed() {
	if err := registry.AddConfigNeed(instancePlugin, registry.ConfigNeed{
		Path:      []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, configRoot},
		Value:     registry.AnyValue,
		Providers: []string{Name},
	}); err != nil {
		panic("BUG: " + Name + ": config need of the network instances: " + err.Error())
	}
}

// blockPath is the config path of the `redistribute` block of a section, as an operator
// types it. An empty instance is the top-level block.
func blockPath(instance string) string {
	if instance == "" {
		return configRoot
	}
	return ni.ConfigRoot + " " + ni.InstanceListKey + " " + configtext.QuoteCommandWord(instance) + " " + configRoot
}
