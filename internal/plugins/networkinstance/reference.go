// Design: docs/architecture/cli/command-namespacing.md -- a leaf that names a network instance
// Related: register.go -- registers networkInstanceReference
// Related: cmd_show.go -- writeHeld, which bounds the names a refusal lists

package networkinstance

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// referenceSourceName names the ze:reference source of the
// network-instance-name type (ze-network-instance-conf.yang).
const referenceSourceName = pluginName

// networkInstanceReference answers the network instances one config holds:
// the default instance, which every config has, and each `network { instance }`
// entry of root. root is in Tree.ToPluginMap form.
//
// It judges no entry: validateNetworkInstanceTree does.
func networkInstanceReference(root map[string]any, _ []string) yang.ReferenceAnswer {
	network, _ := root[ni.ConfigRoot].(map[string]any) // no network block declares no named instance
	names := []string{ni.DefaultName}
	for _, entry := range configvalue.ListEntries(network[ni.InstanceListKey]) {
		if entry.Key == "" {
			continue
		}
		if entry.Key == ni.DefaultName {
			continue
		}
		names = append(names, entry.Key)
	}
	return yang.ReferenceAnswer{
		Names: names,
		Check: func(value string) error { return checkInstanceName(value, names) },
	}
}

// checkInstanceName accepts a name names holds and refuses any other, listing
// what names holds and saying how to configure one.
func checkInstanceName(value string, names []string) error {
	if slices.Contains(names, value) {
		return nil
	}
	var problem, why, fix textbuf.Buffer
	problem.Str("no network instance is named ").Quoted(value)
	why.Str("the network instances of this config are ")
	writeHeld(&why, names)
	fix.Str("configure it with network { instance ").Str(configtext.QuoteCommandWord(value)).
		Str(" { table <1000-1999>; } }, or write ").Str(ni.DefaultName).Str(" or another listed name")
	return opererr.New(problem.String(), why.String(), fix.String())
}
