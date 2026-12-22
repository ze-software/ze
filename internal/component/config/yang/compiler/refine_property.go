// Design: docs/architecture/config/yang-config-design.md -- a use of a grouping can refine its nodes
// RFC: standards/rfc/short/rfc7950.md -- Section 7.13.2, the refinements each node kind admits
// Overview: refine.go -- finds the target of each refine statement

package compiler

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	gyang "github.com/openconfig/goyang/pkg/yang"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// refineKinds are the node kinds each restricted refinement admits. A
// refinement with no row (description, reference, config) admits any node.
//
// RFC 7950 Section 7.13.2:
// "A leaf or choice node may get a default value, or a new default value if it already had one."
// "A leaf-list node may get a set of default values, or a new set of default values if it already had defaults"
// "A leaf, anydata, anyxml, or choice node may get a different "mandatory" statement."
// "A container node may get a "presence" statement."
// "A leaf, leaf-list, list, container, anydata, or anyxml node may get additional "must" expressions."
// "A leaf-list or list node may get a different "min-elements" or "max-elements" statement."
// "A leaf, leaf-list, list, container, choice, case, anydata, or anyxml node may get additional "if-feature" expressions."
var refineKinds = map[string][]model.NodeKind{
	"default":      {model.NodeLeaf, model.NodeLeafList, model.NodeChoice},
	"mandatory":    {model.NodeLeaf, model.NodeAnyData, model.NodeAnyXML, model.NodeChoice},
	"presence":     {model.NodeContainer},
	"must":         {model.NodeLeaf, model.NodeLeafList, model.NodeList, model.NodeContainer, model.NodeAnyData, model.NodeAnyXML},
	"min-elements": {model.NodeLeafList, model.NodeList},
	"max-elements": {model.NodeLeafList, model.NodeList},
	"if-feature": {
		model.NodeLeaf, model.NodeLeafList, model.NodeList, model.NodeContainer,
		model.NodeChoice, model.NodeCase, model.NodeAnyData, model.NodeAnyXML,
	},
}

// applyProperties changes target as refine's substatements say. It checks
// every substatement against target's kind before it changes anything. Slices
// and the list attributes are replaced, never written through: goyang's copy
// of a grouping shares them with the grouping.
func (r *refiner) applyProperties(refine *gyang.Refine, target *gyang.Entry) error {
	kind, err := emitNodeKind(target)
	if err != nil {
		return err
	}
	keyword := target.Node.Kind()
	if kind == model.NodeLeafList {
		keyword = keywordLeafList // goyang gives a leaf-list the AST of a leaf.
	}
	for _, property := range refine.Statement().SubStatements() {
		admitted, restricted := refineKinds[property.Keyword]
		if restricted && !slices.Contains(admitted, kind) {
			return refuseRefine(refine, property.Keyword+" cannot refine a "+keyword)
		}
	}
	if target.Extra == nil {
		target.Extra = make(map[string][]any)
	}
	if err := refineScalars(refine, target, kind); err != nil {
		return err
	}
	if refine.Config != nil {
		r.clearInventedCase(target)
	}
	if err := refineBounds(refine, target); err != nil {
		return err
	}
	if len(refine.IfFeature) > 0 {
		// RFC 7950 Section 7.20.2: "A leaf that is a list key MUST NOT have any "if-feature" statements."
		if isListKey(target) {
			return refuseRefine(refine, "if-feature cannot refine a list key (RFC 7950 Section 7.20.2)")
		}
		for _, feature := range refine.IfFeature {
			target.Extra["if-feature"] = append(slices.Clip(target.Extra["if-feature"]), feature)
		}
	}
	for _, must := range refine.Must {
		target.Extra["must"] = append(slices.Clip(target.Extra["must"]), must)
	}
	return r.refineExtensions(refine, target)
}

// clearInventedCase takes off the case goyang invented around the shorthand
// choice member target the config it copied from that member, once a refine
// changes the member's. The module gave that case no config, so it inherits
// the choice's, and the stale copy would be judged as a config above target. A
// case a refine configured itself keeps what the refine said.
func (r *refiner) clearInventedCase(target *gyang.Entry) {
	parent := target.Parent
	if parent == nil {
		return
	}
	if !parent.IsCase() {
		return
	}
	if parent.Node.Statement().Keyword == keywordCase {
		return
	}
	if r.set.refined[parent]&model.PropertyConfig != 0 {
		return
	}
	parent.Config = gyang.TSUnset
}

// refineScalars replaces each property a node holds once.
func refineScalars(refine *gyang.Refine, target *gyang.Entry, kind model.NodeKind) error {
	if refine.Description != nil {
		target.Description = refine.Description.Name
	}
	if refine.Reference != nil {
		target.Extra["reference"] = []any{refine.Reference}
	}
	if refine.Presence != nil {
		target.Extra["presence"] = []any{refine.Presence}
	}
	if refine.Config != nil {
		state, err := refineTriState(refine, "config", refine.Config.Name)
		if err != nil {
			return err
		}
		target.Config = state
	}
	if refine.Mandatory != nil {
		state, err := refineTriState(refine, "mandatory", refine.Mandatory.Name)
		if err != nil {
			return err
		}
		target.Mandatory = state
	}
	if refine.Default == nil {
		return nil
	}
	// RFC 7950 Section 7.9.3: "The argument is the identifier of the default "case" statement."
	if kind == model.NodeChoice && target.Dir[refine.Default.Name] == nil {
		return refuseRefine(refine, "default "+strconv.Quote(refine.Default.Name)+" names no case of the choice")
	}
	// RFC 7950 Section 7.13.2: "the set of refined default values replaces the
	// defaults already given."
	target.Default = []string{refine.Default.Name}
	return nil
}

func refineTriState(refine *gyang.Refine, keyword, value string) (gyang.TriState, error) {
	switch value {
	case "true":
		return gyang.TSTrue, nil
	case "false":
		return gyang.TSFalse, nil
	}
	return gyang.TSUnset, refuseRefine(refine, keyword+" "+strconv.Quote(value)+" is neither true nor false")
}

// refineBounds replaces the element bounds of a list or leaf-list.
func refineBounds(refine *gyang.Refine, target *gyang.Entry) error {
	if refine.MinElements == nil && refine.MaxElements == nil {
		return nil
	}
	bounds := gyang.NewDefaultListAttr()
	if target.ListAttr != nil {
		*bounds = *target.ListAttr
	}
	if refine.MinElements != nil {
		value, err := strconv.ParseUint(refine.MinElements.Name, 10, 64)
		if err != nil {
			return refuseRefine(refine, "min-elements "+strconv.Quote(refine.MinElements.Name)+" is not a non-negative integer")
		}
		bounds.MinElements = value
	}
	if refine.MaxElements != nil {
		value := uint64(math.MaxUint64)
		if refine.MaxElements.Name != "unbounded" {
			parsed, err := strconv.ParseUint(refine.MaxElements.Name, 10, 64)
			if err != nil {
				return refuseRefine(refine, "max-elements "+strconv.Quote(refine.MaxElements.Name)+" is neither a positive integer nor unbounded")
			}
			if parsed == 0 {
				return refuseRefine(refine, "max-elements 0 is not a positive integer")
			}
			value = parsed
		}
		bounds.MaxElements = value
	}
	target.ListAttr = bounds
	return nil
}

// isListKey reports whether entry is a key leaf of the list that holds it.
func isListKey(entry *gyang.Entry) bool {
	return entry.Parent != nil && entry.Parent.IsList() &&
		slices.Contains(strings.Fields(entry.Parent.Key), entry.Name)
}

// refineExtensions replaces the uses on target of each extension refine carries
// by every use refine carries of it, in the order written.
//
// RFC 7950 Section 7.13.2: "Any node can get refined extensions, if the
// extension allows refinement."
//
// RFC 7950 Section 7.19 leaves the way an extension says so to the extension.
// In Ze it is the ze:refinable statement inside the extension's own
// declaration, so a module that declares an extension decides for it.
//
// Two uses of one extension in one refine are kept, not refused: RFC 7950 sets
// no limit on how often a statement carries an extension, so a node may be
// written with both, and a refine must be able to say what a node can.
func (r *refiner) refineExtensions(refine *gyang.Refine, target *gyang.Entry) error {
	if len(refine.Extensions) == 0 {
		return nil
	}
	replaced := make(map[*gyang.Extension]bool, len(refine.Extensions))
	for _, statement := range refine.Extensions {
		declared, found := extensionOf(refine, statement)
		if !found {
			return refuseRefine(refine, "extension "+statement.Keyword+" is not declared by any module this one imports")
		}
		if !allowsRefinement(declared) {
			return refuseRefine(refine, "extension "+statement.Keyword+" does not allow refinement; its declaration carries no ze:refinable")
		}
		replaced[declared] = true
	}
	if r.extensionSources == nil {
		r.extensionSources = indexExtensionSources(r.set)
	}
	kept := make([]*gyang.Statement, 0, len(target.Exts)+len(refine.Extensions))
	for _, held := range target.Exts {
		source, indexed := r.extensionSources[held]
		if indexed {
			if declared, known := extensionOf(source, held); known && replaced[declared] {
				continue
			}
		}
		kept = append(kept, held)
	}
	kept = append(kept, refine.Extensions...)
	target.Exts = kept
	return nil
}

// extensionOf answers the declaration of the extension statement uses, whose
// prefix is read in the module that holds scope, and false when it has none.
func extensionOf(scope gyang.Node, statement *gyang.Statement) (*gyang.Extension, bool) {
	prefix, keyword, qualified := strings.Cut(statement.Keyword, ":")
	if !qualified {
		return nil, false
	}
	declaring := gyang.FindModuleByPrefix(scope, prefix)
	if declaring == nil {
		return nil, false
	}
	extension := findExtension(declaring, keyword)
	return extension, extension != nil
}

// refinableExtension is the extension of ze-extensions that marks another
// extension as one a refine statement may replace.
const refinableExtension = "refinable"

func allowsRefinement(extension *gyang.Extension) bool {
	return slices.ContainsFunc(extension.Extensions, func(statement *gyang.Statement) bool {
		marker, found := extensionOf(extension, statement)
		return found && marker.Name == refinableExtension &&
			belongingModule(gyang.RootNode(marker)) == "ze-extensions"
	})
}

// checkRefined refuses the combinations a refine can leave behind that the
// checks of the statements themselves never saw. It runs after every refine,
// so an outer refine that repairs an inner one is judged by its result. The
// schema builder judges a leaf's default against its type, mandatory and
// min-elements.
func (r *refiner) checkRefined() {
	for _, held := range r.refined {
		entry := held.entry
		// RFC 7950 Section 7.9.3: "The "default" statement MUST NOT be present on choices where "mandatory" is "true"."
		if entry.IsChoice() && len(entry.Default) > 0 && entry.Mandatory == gyang.TSTrue {
			r.errs = append(r.errs, refuseRefine(held.statement, "the choice has both a default and mandatory true (RFC 7950 Section 7.9.3)"))
		}
		if held.config == nil {
			continue
		}
		if insideOperation(entry) {
			continue
		}
		// RFC 7950 Section 7.21.1: "If a node has "config" set to "false", no node underneath it can have "config" set to "true"."
		if entry.Config == gyang.TSTrue && entry.Parent != nil && entry.Parent.ReadOnly() {
			r.errs = append(r.errs, refuseRefine(held.config, "config true is under a node with config false (RFC 7950 Section 7.21.1)"))
		}
		if entry.Config == gyang.TSFalse && holdsConfigTrue(entry) {
			r.errs = append(r.errs, refuseRefine(held.config, "config false is above a node with config true (RFC 7950 Section 7.21.1)"))
		}
	}
}

// insideOperation reports whether entry is part of an rpc, action or
// notification, where RFC 7950 ignores the config statement.
func insideOperation(entry *gyang.Entry) bool {
	for ; entry != nil; entry = entry.Parent {
		if entry.RPC != nil {
			return true
		}
		if slices.Contains([]gyang.EntryKind{gyang.InputEntry, gyang.OutputEntry, gyang.NotificationEntry}, entry.Kind) {
			return true
		}
	}
	return false
}

// holdsConfigTrue reports whether a node below entry declares config true. The
// recursion is over the finite schema tree goyang built.
//
// RFC 7950 Section 7.16: "Since the notification tree is not part of any
// datastore, all "config" statements for nodes in the notification tree are
// ignored."
func holdsConfigTrue(entry *gyang.Entry) bool {
	for _, child := range entry.Dir {
		if child.Kind == gyang.NotificationEntry {
			continue
		}
		if child.Config == gyang.TSTrue {
			return true
		}
		if holdsConfigTrue(child) {
			return true
		}
	}
	return false
}

func refuseRefine(refine *gyang.Refine, fault string) error {
	return fmt.Errorf("%s: refine %q: %w (RFC 7950 Section 7.13.2)", gyang.Source(refine), refine.Name, errors.New(fault))
}
