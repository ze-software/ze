// Design: docs/architecture/web-interface.md -- what a display path may render
// Related: handler_config_form.go -- parseConfigFormFields, the write half
// Related: editor.go -- EditorManager.SetValue, the other write half

package web

import (
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
)

// A stored secret must never reach a response body. type="password" hides the
// characters on screen and does nothing to the bytes. The page source, the
// browser cache and any proxy that reads the document all hold the value.
//
// The schema is the one authority on which leaf holds a secret, and
// config.LeafHoldsSecret is the one function that reads it. Masking on
// ze:bcrypt alone published every ze:sensitive leaf, l2tp/shared-secret and the
// IPsec pre-shared secret among them.
//
// Three shapes reach a display path, so three entry points cover them.
//
//   - The schema node is in hand: maskSecretLeaf. It also covers a value that
//     never came from the tree, such as the leaf a form post re-renders.
//   - A page builds its own view data from tree reads: config.MaskSecrets. The
//     leaf identity is gone by the time the value reaches a field, so the tree
//     the page reads is masked instead.
//   - A whole subtree is serialized as text, in the web CLI terminal:
//     config.MaskSecrets again, before the serializer runs.
//
// config.SecretDataPlaceholder is the masked form on every route, which keeps
// the placeholder pair intact. parseConfigFormFields (handler_config_form.go)
// and EditorManager.SetValue (editor.go) read the placeholder back as "the
// operator did not touch this field", and config.RejectMaskedSecretLeaves
// refuses it at commit, load and upload. An empty field still deletes the leaf,
// and a new value still writes.
//
// One value cannot survive the round trip: a secret whose real text IS the
// placeholder. The write half reads it as "unchanged" and the save stores
// nothing. The placeholder is 17 bytes of C comment, so no generated credential
// produces it. The alternative is a display path that leaks whenever an
// operator picks the wrong string.

// webMasksLeaf reports whether a web form input or validation message must hide
// leaf's value. Config templates can carry secrets inline and mask those
// secrets with config.MaskTemplateSource alongside ze:sensitive / ze:bcrypt
// leaves.
func webMasksLeaf(leaf *config.LeafNode) bool {
	return config.LeafHoldsSecret(leaf) || (leaf != nil && leaf.ConfigTemplate)
}

// maskSecretLeaf answers the value a display path renders for one leaf. An
// empty value stays empty, so an unset secret renders no placeholder and the
// field reads as unconfigured. For a ze:config-template leaf without an explicit
// schema, maskLeafValue falls back to the process YANG schema.
func maskSecretLeaf(leaf *config.LeafNode, value string) string {
	return maskLeafValue(nil, leaf, value)
}

// maskLeafValue answers the display value for one leaf using schema when
// masking secrets inside a ze:config-template leaf. Non-secret lines of a
// readable template stay visible while secrets become config.SecretDataPlaceholder.
func maskLeafValue(schema *config.Schema, leaf *config.LeafNode, value string) string {
	if value == "" {
		return value
	}
	if leaf != nil && leaf.ConfigTemplate {
		if schema == nil {
			if loaded, err := config.YANGSchema(); err == nil {
				schema = loaded
			}
		}
		return config.MaskTemplateSource(value, schema, config.DisplayStrip)
	}
	if !config.LeafHoldsSecret(leaf) {
		return value
	}

	return config.SecretDataPlaceholder
}

// templateFormBodyBytesMax is the body limit for POSTs to paths that carry a
// ze:config-template leaf: three times the 64 KiB source bound plus 64 KiB for
// form metadata and sibling fields.
const templateFormBodyBytesMax = int64(config.TemplateSourceOctetsMax)*3 + (64 << 10)

// standardFormBodyBytesMax is the default body limit for leaf, form, and add POSTs.
const standardFormBodyBytesMax = 65536

// formBodyLimitForPath returns templateFormBodyBytesMax when path in schema
// holds a ze:config-template leaf, and standardFormBodyBytesMax otherwise. When
// recursive is false it checks only path itself and its direct children.
func formBodyLimitForPath(schema *config.Schema, path []string, recursive bool) int64 {
	if schema == nil {
		return standardFormBodyBytesMax
	}
	if len(path) == 0 {
		return standardFormBodyBytesMax
	}
	node, err := walkSchema(schema, path)
	if err != nil {
		return standardFormBodyBytesMax
	}
	if node == nil {
		return standardFormBodyBytesMax
	}
	if nodeHoldsConfigTemplate(node, recursive) {
		return templateFormBodyBytesMax
	}
	return standardFormBodyBytesMax
}

// nodeHoldsConfigTemplate reports whether node (or its descendants when
// recursive is true) contains a leaf marked ze:config-template. Recursion is
// bounded by the finite YANG schema depth.
func nodeHoldsConfigTemplate(node config.Node, recursive bool) bool {
	if leaf, ok := node.(*config.LeafNode); ok {
		return leaf.ConfigTemplate
	}
	cp, ok := node.(childLister)
	if !ok {
		return false
	}
	for _, name := range cp.Children() {
		child := cp.Get(name)
		if leaf, isLeaf := child.(*config.LeafNode); isLeaf && leaf.ConfigTemplate {
			return true
		}
		if recursive && nodeHoldsConfigTemplate(child, true) {
			return true
		}
	}
	return false
}

// normalizeTemplateBrowserText normalizes browser textarea CRLF line endings
// to LF while keeping leading and trailing blank lines intact.
func normalizeTemplateBrowserText(value string) string {
	return strings.ReplaceAll(value, "\r\n", "\n")
}

// templateMatchesMaskedSource reports whether submitted equals the masked
// display form of stored, ignoring leading and trailing whitespace after
// normalizing CRLF to LF. An unset stored template matches nothing.
func templateMatchesMaskedSource(schema *config.Schema, stored, submitted string) bool {
	if stored == "" {
		return false
	}
	masked := config.MaskTemplateSource(stored, schema, config.DisplayStrip)
	return strings.TrimSpace(normalizeTemplateBrowserText(submitted)) == strings.TrimSpace(masked)
}

// rejectMaskedTemplateValue checks whether value for a ze:config-template leaf
// at path+leaf contains a display placeholder, using config.RejectMaskedTemplateSources.
func rejectMaskedTemplateValue(schema *config.Schema, path []string, leaf, value string) error {
	if value == "" {
		return nil
	}
	if tree, ok := treeForLeafValue(schema, path, leaf, value); ok {
		return config.RejectMaskedTemplateSources(tree, schema)
	}
	hasPlaceholder := strings.Contains(value, config.SecretDataPlaceholder) || strings.Contains(value, redact.Placeholder)
	if hasPlaceholder {
		return opererr.New(
			"a template holds the text that Ze prints in place of a secret: "+leaf,
			"the template was copied from a display that hides secrets, and to store it would lose each hidden secret",
			"write the secret again on that line, as the text that `ze secret encode` prints or, for a login password, the hash that `ze passwd` prints. The edit-authorized raw config download shows the stored text. Where the line is a comment or holds no secret, remove the placeholder")
	}
	return nil
}

// treeForLeafValue constructs a minimal config.Tree holding leaf=value at the
// schema path path, so config.RejectMaskedTemplateSources can inspect it.
func treeForLeafValue(schema *config.Schema, path []string, leaf, value string) (*config.Tree, bool) {
	if schema == nil {
		return nil, false
	}
	root := config.NewTree()
	cur := root
	var curSchema schemaGetter = schema

	for i := 0; i < len(path); {
		name := path[i]
		node := curSchema.Get(name)
		if node == nil {
			return nil, false
		}
		switch n := node.(type) {
		case *config.ContainerNode, *config.FlexNode:
			cur = cur.GetOrCreateContainer(name)
			sg, ok := node.(schemaGetter)
			if !ok {
				return nil, false
			}
			curSchema = sg
			i++
		case *config.ListNode:
			addr, err := config.ListPathStep(name, n, path[i+1:])
			if err != nil {
				return nil, false
			}
			entry := config.NewTree()
			cur.AddListEntry(name, addr.Key, entry)
			cur = entry
			curSchema = n
			i += 1 + addr.Tokens
		case *config.InlineListNode:
			key := config.KeyDefault
			step := 1
			if i+1 < len(path) && n.Get(path[i+1]) == nil {
				key = path[i+1]
				step = 2
			}
			entry := config.NewTree()
			cur.AddListEntry(name, key, entry)
			cur = entry
			curSchema = n
			i += step
		default:
			return nil, false
		}
	}
	cur.Set(leaf, value)
	return root, true
}

// maskSecretInMessage answers the error text a refusal may publish about one
// leaf. A refused write reaches the browser twice, as the error fragment in the
// response body and as the toast assets/notification.js builds from it, so an
// error message is a display path and this is its entry point.
//
// The rejected value is what has to go. config.ValidateValue quotes it
// verbatim ("invalid uint16: %q"), and so does every validator that names what
// it refused, which would publish the credential the operator just typed.
// Replacement rather than truncation keeps the rest of the sentence, so the
// operator still reads which rule the value broke.
func maskSecretInMessage(leaf *config.LeafNode, message, value string) string {
	if !webMasksLeaf(leaf) {
		return message
	}

	return config.MaskSecretInMessage(message, value)
}
