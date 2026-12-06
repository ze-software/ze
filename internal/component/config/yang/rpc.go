// Design: docs/architecture/config/yang-config-design.md — YANG schema handling

package yang

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// RPCMeta describes an RPC extracted from a YANG module.
//
// ShortHelp and Description are the two help texts a command node also declares
// (command.go, mergeYANGEntry): the ze:help extension is the one-line SUMMARY
// that every list row and table cell renders, and the YANG description beside
// it is the LONG explanation a help page prints. Neither is derived from the
// other, and an empty Description means nobody has written the explanation yet.
type RPCMeta struct {
	// WireMethod is the name the rpc is published under. ExtractRPCs fills it
	// only from an explicit ze:method statement on the rpc; PublishedRPCs
	// fills it from the ze:command node that points at the rpc. The module
	// name never contributes to it.
	WireMethod  string
	Module      string     // YANG module name (e.g., "ze-bgp-api")
	Name        string     // RPC name in kebab-case (e.g., "peer-list")
	ShortHelp   string     // One-line summary, from the ze:help extension
	Description string     // Long explanation, from the YANG description
	Input       []LeafMeta // Input parameter leaves
	Output      []LeafMeta // Output parameter leaves
}

// LeafMeta describes a leaf parameter from a YANG RPC input/output or a
// notification body. ShortHelp and Description are the leaf's two declared
// texts; neither is derived from the other, and an empty Description means
// nobody has written the explanation yet.
type LeafMeta struct {
	Name        string // Leaf name
	Type        string // YANG type name
	ShortHelp   string // One-line summary, from the ze:help extension
	Description string // Long explanation, from the YANG description
	Mandatory   bool   // Whether this parameter is required
}

// NotificationMeta describes a notification extracted from a YANG module.
type NotificationMeta struct {
	// WireMethod is the event name, from the notification's ze:method
	// statement, and empty when the notification declares none.
	WireMethod string
	Module     string     // YANG module name
	Name       string     // Notification name in kebab-case
	ShortHelp  string     // One-line summary, from the ze:help extension
	Leaves     []LeafMeta // Notification data leaves
}

// ExtractRPCs returns the RPCs of a linked module and their resolved input
// and output leaves. A missing module or an empty operation table answers nil.
func ExtractRPCs(schema *Resolved, moduleName string) []RPCMeta {
	module, found := schema.Module(moduleName)
	var operations []*model.Node
	if found {
		operations = module.RPCs
	}

	if len(operations) == 0 {
		return nil
	}
	rpcs := make([]RPCMeta, 0, len(operations))
	for _, rpc := range operations {
		meta := RPCMeta{
			WireMethod:  GetMethodExtension(rpc.Extensions),
			Module:      moduleName,
			Name:        rpc.Name,
			ShortHelp:   GetHelpExtension(rpc.Extensions),
			Description: rpc.Description,
		}
		for _, child := range rpc.Children {
			// An operation's input and output carry its leaves; no other child does.
			//exhaustive:ignore
			switch child.Kind {
			case model.NodeInput:
				meta.Input = operationLeaves(child)
			case model.NodeOutput:
				meta.Output = operationLeaves(child)
			default:
				continue
			}
		}
		rpcs = append(rpcs, meta)
	}
	return rpcs
}

// ExtractNotifications returns the notification metadata of a linked module.
func ExtractNotifications(schema *Resolved, moduleName string) []NotificationMeta {
	module, found := schema.Module(moduleName)
	var events []*model.Node
	if found {
		events = module.Notifications
	}

	if len(events) == 0 {
		return nil
	}
	notifications := make([]NotificationMeta, 0, len(events))
	for _, node := range events {
		notifications = append(notifications, NotificationMeta{
			WireMethod: GetMethodExtension(node.Extensions),
			Module:     moduleName,
			Name:       node.Name,
			ShortHelp:  GetHelpExtension(node.Extensions),
			Leaves:     operationLeaves(node),
		})
	}
	return notifications
}

// operationLeaves retains the RPC metadata contract. Leaves directly
// declared in this block come first in source order. Leaves brought in by
// uses or augment follow in name order. Structural children are left to
// callers that consume the full linked operation schema.
func operationLeaves(parent *model.Node) []LeafMeta {
	var leaves, grouped []LeafMeta
	for _, node := range parent.Children {
		if node.Kind != model.NodeLeaf && node.Kind != model.NodeLeafList {
			continue
		}
		leaf := LeafMeta{
			Name:        node.Name,
			ShortHelp:   GetHelpExtension(node.Extensions),
			Description: node.Description,
			Mandatory:   node.Mandatory == model.True,
		}
		if node.Type != nil {
			leaf.Type = node.Type.Name
		}
		if operationDeclaresLeaf(parent.Order, node.Order) {
			leaves = append(leaves, leaf)
		} else {
			grouped = append(grouped, leaf)
		}
	}
	slices.SortFunc(grouped, func(left, right LeafMeta) int {
		return strings.Compare(left.Name, right.Name)
	})
	return append(leaves, grouped...)
}

// operationDeclaresLeaf compares source ancestry, which uses and augments
// retain even after instantiation.
func operationDeclaresLeaf(parent, child model.OrderKey) bool {
	return child.Module == parent.Module && child.Source == parent.Source &&
		len(child.Position) == len(parent.Position)+1 &&
		slices.Equal(child.Position[:len(parent.Position)], parent.Position)
}
