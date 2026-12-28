// Design: docs/architecture/config/yang-config-design.md -- schema extension readers.

package yang

import (
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

const zeExtensionsModule = "ze-extensions"

// MatchesExtension compares the local keyword of a checked extension.
// The readers historically accept the keyword under any declared prefix.
func MatchesExtension(extension model.Extension, name string) bool {
	return extension.Name.Local == name
}

func extensionArgument(extensions []model.Extension, name string) string {
	for _, extension := range extensions {
		if MatchesExtension(extension, name) {
			return extension.Argument
		}
	}
	return ""
}

// GetHelpExtension returns the whole ze:help summary as the author wrote it.
// Callers read the long explanation from model.Node.Description.
func GetHelpExtension(extensions []model.Extension) string {
	return extensionArgument(extensions, "help")
}

// IsHelpExtension reports whether the statement declares a node's summary.
func IsHelpExtension(extension model.Extension) bool {
	return MatchesExtension(extension, "help")
}

// MakeHelpExtension constructs the statement when a completion view merges
// the summaries attached to several equivalent nodes.
func MakeHelpExtension(argument string) model.Extension {
	return model.Extension{
		Name:        model.QualifiedName{Module: zeExtensionsModule, Local: "help"},
		Argument:    argument,
		HasArgument: true,
	}
}

// HasSourcedAddressGroupReader reports whether node carries
// ze:sourced-address-group-reader, meaning its consumer reads sourced policy
// address groups and follows their refreshes without a commit.
func HasSourcedAddressGroupReader(node *model.Node) bool {
	return hasZeExtension(node, "sourced-address-group-reader")
}

// HasPacketSetAddressGroupReader reports whether node carries
// ze:packet-set-address-group-reader, meaning its consumer can match
// packet-learned (dynamic) policy address groups.
func HasPacketSetAddressGroupReader(node *model.Node) bool {
	return hasZeExtension(node, "packet-set-address-group-reader")
}

// HasPacketSetAddressGroupTarget reports whether node carries
// ze:packet-set-address-group-target, meaning it requires an @<name> reference
// to a packet-learned (dynamic) policy address group only.
func HasPacketSetAddressGroupTarget(node *model.Node) bool {
	return hasZeExtension(node, "packet-set-address-group-target")
}

// HasConfigTemplateExtension reports whether node carries ze:config-template,
// meaning its value is configuration text with placeholders.
func HasConfigTemplateExtension(node *model.Node) bool {
	return hasZeExtension(node, "config-template")
}

// HasNoOverrideExtension reports whether node carries ze:no-override, meaning
// no configuration override can replace the list or an entry of it.
func HasNoOverrideExtension(node *model.Node) bool {
	return hasZeExtension(node, "no-override")
}

// GetBackendExtension returns ze:backend names in extension order with
// duplicates removed. It returns nil for an unrestricted node.
func GetBackendExtension(node *model.Node) []string {
	if node == nil {
		return nil
	}
	var names []string
	var seen map[string]bool
	for _, extension := range node.Extensions {
		if !MatchesExtension(extension, "backend") {
			continue
		}
		for name := range strings.FieldsSeq(extension.Argument) {
			if seen == nil {
				seen = make(map[string]bool)
			}
			if seen[name] {
				continue
			}
			seen[name] = true
			names = append(names, name)
		}
	}
	return names
}
