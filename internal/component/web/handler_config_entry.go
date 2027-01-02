// Design: docs/architecture/web-interface.md -- List entry add/rename handlers and add-form overlay
// Overview: handler_config.go -- Config tree view handlers

package web

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errPathDoesNotEndAtA = errors.New("path does not end at a named list entry")
)

// handleConfigAdd returns a POST handler for /config/add/<yang-path>/.
// It creates a list entry and sets any form field values.
// The entry key comes from the URL path (last segment) or the "name" form field.
// Form fields with "field:" prefix set values on the new entry (e.g., field:remote/ip=1.2.3.4).
// For HTMX requests, returns the updated list table fragment.
func handleConfigAdd(mgr *EditorManager, schema *config.Schema, renderer *Renderer) http.HandlerFunc {
	return HandleConfigAddWithAuthorizer(mgr, schema, renderer, nil)
}

// HandleConfigAddWithAuthorizer returns a POST handler for /config/add/<yang-path>/
// that enforces profile-based RBAC before mutating the user's draft.
func HandleConfigAddWithAuthorizer(mgr *EditorManager, schema *config.Schema, renderer *Renderer, authorizer aaa.Authorizer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		username := GetUsernameFromRequest(r)
		if username == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !authorizeWebConfigMutation(w, r, authorizer, username, webCommandConfigAdd) {
			return
		}

		parsed, err := ParseURL(r)
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, formBodyLimitForPath(schema, parsed.Path, true))
		if parseErr := r.ParseForm(); parseErr != nil {
			http.Error(w, "bad form data", http.StatusBadRequest)
			return
		}

		path := parsed.Path
		if node, nodeErr := walkSchema(schema, path); nodeErr == nil {
			if inline, ok := node.(*config.InlineListNode); ok {
				handleInlineListAdd(w, r, mgr, schema, username, path, inline)
				return
			}
		}

		// Accept entry key from "name" form field (HTMX form) or URL path (JS).
		// The first key value keeps its case, as the CLI's `set` stores it. For
		// a multi-leaf key the address goes on with each other key leaf the
		// form posted, as `name value` (`fe80::b interface zbl1`).
		if name := r.FormValue("name"); name != "" {
			listNode, isList := findListNode(schema, path)
			path = append(path, name)
			if isList && listNode.HasMultiLeafKey() {
				for _, leaf := range listNode.KeyLeafNames()[1:] {
					if value := r.FormValue("field:" + leaf); value != "" {
						path = append(path, leaf, value)
					}
				}
			}
		} else if len(path) > 0 {
			// Keyless list: auto-generate a sequential key.
			if listNode, ok := findListNode(schema, path); ok && listNode.KeyName == "" {
				var existing []string
				mgr.ReadTree(username, func(tree *config.Tree) {
					existing = collectListKeys(tree, schema, path)
				})
				path = append(path, textbuf.StringInt(int64(len(existing)+1)))
			}
		}

		// The path ends at the entry's address, read by the codec's one rule.
		target, atEntry, addrErr := config.WalkListEntryPath(schema, path)
		if addrErr != nil {
			var refusal *opererr.Error
			if existing, ok := errors.AsType[*opererr.Error](addrErr); ok {
				refusal = existing
			} else {
				refusal = opererr.Wrap(addrErr, "The new entry has no valid list address.", "Ze could not identify the list and all of its key fields; no entry was added.", "Open the list, press Add entry and fill in every key field")
			}
			http.Error(w, refusal.Error(), http.StatusBadRequest)
			return
		}
		if !atEntry || target.End != len(path) {
			http.Error(w, "path must include list name and entry key", http.StatusBadRequest)
			return
		}

		// Validate all fields BEFORE creating the entry.
		entryKey := target.Address.Key
		listPath := path[:len(target.ParentPath)+1]
		// The draft is opened here when none is: snapshotTree answers nil before
		// the first request and after a discard, and the checks below would then
		// let a taken key and a taken unique value pass.
		tree, openErr := mgr.viewTree(username)
		if openErr != nil {
			var tb textbuf.Buffer
			returnAddError(w, r, renderer, schema, mgr, username, listPath, tb.Str("create entry: ").Str(refusalMessage(openErr)).String())
			return
		}
		listNode, walkErr := walkSchema(schema, listPath)
		if walkErr != nil {
			http.Error(w, "invalid list path", http.StatusBadRequest)
			return
		}

		// Check duplicate key.
		if slices.Contains(collectListKeys(tree, schema, listPath), entryKey) {
			returnAddError(w, r, renderer, schema, mgr, username, listPath, fmt.Sprintf("entry %q already exists", entryKey))
			return
		}

		// Enforce ze:required fields: reject if missing and no inherited value.
		if ln, ok := listNode.(*config.ListNode); ok && len(ln.Required) > 0 {
			parentTree := resolveParentDefaults(tree, schema, listPath)
			for _, reqPath := range ln.Required {
				fieldStr := textbuf.Join(reqPath, "/")
				var tb textbuf.Buffer
				formVal := strings.TrimSpace(r.FormValue(tb.Str("field:").Str(fieldStr).String()))
				inherited := resolveInheritedValue(parentTree, fieldStr)
				if formVal == "" && inherited == "" {
					returnAddError(w, r, renderer, schema, mgr, username, listPath,
						fmt.Sprintf("required field %q is missing", fieldStr))
					return
				}
			}
		}

		// Collect and validate field values before any mutation.
		type fieldSet struct {
			fieldPath, leaf, parentSuffix, value string
			leafNode                             *config.LeafNode
		}
		var fields []fieldSet
		for formKey, values := range r.PostForm {
			if !strings.HasPrefix(formKey, "field:") || len(values) == 0 {
				continue
			}
			fieldPath := strings.TrimPrefix(formKey, "field:")
			var fieldLeaf *config.LeafNode
			if ln, ok := listNode.(*config.ListNode); ok {
				fieldLeaf = resolveListLeaf(ln, fieldPath)
			}
			isTemplate := fieldLeaf != nil && fieldLeaf.ConfigTemplate
			var value string
			if isTemplate {
				value = normalizeTemplateBrowserText(values[0])
				if strings.TrimSpace(value) == "" {
					continue
				}
			} else {
				value = strings.TrimSpace(values[0])
				if value == "" {
					continue
				}
			}
			// A non-first key leaf is part of the address, which already
			// validated it and writes it on the entry it creates.
			if slices.ContainsFunc(target.Address.Pairs, func(p config.ListKeyPair) bool { return p.Leaf == fieldPath }) {
				continue
			}
			// The overlay prefills a secret field with the display placeholder
			// (inheritedFieldValue). Posting it back means the operator supplied
			// no value, so the placeholder text must not become one.
			// For a ze:config-template leaf, any placeholder in the submitted
			// source MUST be refused before creating the entry.
			if !isTemplate && value == config.SecretDataPlaceholder {
				continue
			}

			// Validate value against YANG type.
			if ln, ok := listNode.(*config.ListNode); ok {
				fieldType := resolveLeafType(ln, fieldPath)
				if valErr := config.ValidateValue(fieldType, value); valErr != nil {
					returnAddError(w, r, renderer, schema, mgr, username, listPath,
						fmt.Sprintf("invalid %s: %v", fieldPath, valErr))
					return
				}
				// Check unique constraint only for fields YANG declares unique.
				if slices.Contains(collectUniqueFields(ln), fieldPath) {
					if conflict := checkUniqueConstraint(tree, schema, listPath, entryKey, fieldPath, value); conflict != "" {
						var tb textbuf.Buffer
						msg := tb.Str("duplicate ").Str(fieldPath).Byte(' ').Quoted(value).Str(" (already used by ").Str(conflict).Byte(')').String()
						returnAddError(w, r, renderer, schema, mgr, username, listPath, msg)
						return
					}
				}
			}

			leaf, parentSuffix := splitFieldPath(fieldPath)
			if isTemplate {
				if maskErr := rejectMaskedTemplateValue(schema, addFieldSetPath(path, parentSuffix), leaf, value); maskErr != nil {
					returnAddError(w, r, renderer, schema, mgr, username, listPath,
						maskSecretInMessage(fieldLeaf, refusalMessage(maskErr), value))
					return
				}
			}
			fields = append(fields, fieldSet{fieldPath, leaf, parentSuffix, value, fieldLeaf})
		}

		// All validation passed. Create entry and set fields. The entry key is
		// carried by the entry path itself (CreateEntry records it); it must NOT
		// be written as a child leaf. Emitting `set <list> <key> <keyName> <key>`
		// produces e.g. "bgp peer lab-peer name lab-peer", which the hierarchical
		// parser rejects as "unknown field in peer: name" (the key leaf is not a
		// settable child of its own entry) -- the F8 add-peer commit failure.
		//
		// Every field is judged before the entry exists, so a refused value
		// refuses the add whole, its refusal shown, rather than being dropped
		// after the entry was created (Q-6).
		for _, f := range fields {
			if valErr := mgr.judgeValue(addFieldSetPath(path, f.parentSuffix), f.leaf, f.value); valErr != nil {
				returnAddError(w, r, renderer, schema, mgr, username, listPath,
					maskSecretInMessage(f.leafNode, refusalMessage(valErr), f.value))
				return
			}
		}
		// The creator judges the new entry's key (Q-8a).
		if createErr := mgr.CreateEntry(username, path); createErr != nil {
			var tb textbuf.Buffer
			returnAddError(w, r, renderer, schema, mgr, username, listPath, tb.Str("create entry: ").Str(refusalMessage(createErr)).String())
			return
		}
		for _, f := range fields {
			if setErr := mgr.SetValue(username, addFieldSetPath(path, f.parentSuffix), f.leaf, f.value); setErr != nil {
				serverLogger.Warn("add-entry set field failed", "field", f.fieldPath, "error", setErr)
			}
		}

		// HTMX: return updated list table + commit bar + finder for the parent list path.
		if r.Header.Get("HX-Request") == htmxRequestTrue {
			if r.FormValue("_workbench") == "1" {
				var tb textbuf.Buffer
				target := tb.Str(showPathPrefix).Str(encodeConfigPath(listPath)).Byte('/').String()
				htmxRedirect(w, r, target)
				return
			}
			// Keyless lists: redirect to the new entry so the page reloads with it.
			if ln, ok := listNode.(*config.ListNode); ok && ln.KeyName == "" {
				var tb textbuf.Buffer
				target := tb.Str(showPathPrefix).Str(encodeConfigPath(path)).Byte('/').String()
				htmxRedirect(w, r, target)
				return
			}

			tree = mgr.snapshotTree(username)
			data := buildFragmentData(schema, tree, listPath)
			// A list with no unique field renders no table, so there is no
			// table to swap: reload the list view instead.
			if data.ListTable == nil {
				var tb textbuf.Buffer
				target := tb.Str(showPathPrefix).Str(encodeConfigPath(listPath)).Byte('/').String()
				htmxRedirect(w, r, target)
				return
			}
			tableHTML := renderer.renderComponent("list_table", listTable(data))

			count := mgr.ChangeCount(username)
			commitHTML := renderer.renderComponent("oob_save_ok", oobSaveOK(saveOK(r, authorizer, count)))

			// OOB finder update so the peer count refreshes.
			finderHTML := renderer.renderComponent("finder_oob", finderOOB(data))

			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if _, writeErr := w.Write([]byte(string(tableHTML) + string(commitHTML) + string(finderHTML))); writeErr != nil {
				return
			}
			return
		}

		w.WriteHeader(http.StatusOK)
	}
}

// handleConfigRename returns a POST handler for /config/rename/<entry-path>/.
// It renames a keyed list entry through the per-user session editor and then
// redirects back to the parent list view.
func handleConfigRename(mgr *EditorManager, schema *config.Schema) http.HandlerFunc {
	return HandleConfigRenameWithAuthorizer(mgr, schema, nil)
}

// HandleConfigRenameWithAuthorizer returns a POST handler for /config/rename/<entry-path>/
// that enforces profile-based RBAC before mutating the user's draft.
func HandleConfigRenameWithAuthorizer(mgr *EditorManager, schema *config.Schema, authorizer aaa.Authorizer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		username := GetUsernameFromRequest(r)
		if username == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !authorizeWebConfigMutation(w, r, authorizer, username, webCommandConfigRename) {
			return
		}

		parsed, err := ParseURL(r)
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 65536)
		if err := r.ParseForm(); err != nil {
			http.Error(w, fmt.Sprintf("parse form: %v", err), http.StatusBadRequest)
			return
		}

		// The new key is a destination address: the first key value, then
		// `name value` for a multi-leaf key's other leaves. Each token is
		// validated, and the editor's funnel applies the first-value-only
		// rule and refuses a destination equal to the source. Keys keep
		// their case, as the SSH editor's `rename` keeps it.
		rawDestination := r.FormValue("new-key")
		dst := []string{rawDestination}
		if rawDestination == "" {
			http.Error(w, "missing new-key", http.StatusBadRequest)
			return
		}
		if err := ValidatePathSegments(dst); err != nil {
			http.Error(w, "invalid new key", http.StatusBadRequest)
			return
		}

		parentPath, listName, oldKey, err := resolveNamedListEntryPath(schema, parsed.Path)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		if target, err := config.ResolveListEntryTarget(schema, verbRename, parsed.Path); err == nil && target.Node.HasMultiLeafKey() {
			dst, err = config.ParseEditPath(rawDestination)
			if err != nil {
				var refusal *opererr.Error
				if existing, ok := errors.AsType[*opererr.Error](err); ok {
					refusal = existing
				} else {
					refusal = opererr.Wrap(err, "The destination key cannot be read.", "The rename needs the complete key address, with correctly quoted values; no entry was renamed.", "Enter the complete destination key using the current key as a guide, then press Enter")
				}
				http.Error(w, refusal.Error(), http.StatusBadRequest)
				return
			}
		}

		if err := mgr.RenameListEntry(username, parentPath, listName, oldKey, dst); err != nil {
			status := http.StatusBadRequest
			if strings.Contains(err.Error(), "already exists") {
				status = http.StatusConflict
			}
			// A refused destination key (config.ListEntryDestination): the fix
			// is the `rename` the form stands for, from the root (the form holds
			// no editor position), with that key corrected, as the terminal's
			// rename frames it. The rename overlay shows the body as it is.
			typed := slices.Concat(parsed.Path, []string{"to"}, dst)
			framed := cli.FramedWordRefusal(err, verbRename, nil, typed, len(parsed.Path)+1, nil)
			http.Error(w, renameRefusal(framed, parsed.Path, dst).Error(), status)
			return
		}

		redirectBackOneLevel(w, r, parsed.Path)
	}
}

// resolveNamedListEntryPath returns the list entry a web rename names, by
// the codec's one target walk (which the SSH editor and the web terminal
// call too). The path must end at the entry's address, and an entry of a
// keyless list, or under one, is refused.
func resolveNamedListEntryPath(schema *config.Schema, fullPath []string) (parentPath []string, listName, key string, err error) {
	target, err := config.ResolveListEntryTarget(schema, "rename", fullPath)
	if err != nil {
		return nil, "", "", err
	}
	if target.End != len(fullPath) {
		return nil, "", "", errPathDoesNotEndAtA
	}
	return target.ParentPath, target.ListName, target.Address.Key, nil
}

// returnAddError returns the list table with an error notification for HTMX add requests,
// or a plain HTTP error for non-HTMX requests.
func returnAddError(w http.ResponseWriter, r *http.Request, renderer *Renderer, schema *config.Schema, mgr *EditorManager, username string, listPath []string, errMsg string) {
	if r.Header.Get("HX-Request") != htmxRequestTrue {
		http.Error(w, errMsg, http.StatusConflict)
		return
	}
	tree := mgr.snapshotTree(username)
	data := buildFragmentData(schema, tree, listPath)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	notifHTML := renderer.renderComponent("notification_error", notificationError(notificationErrorData{Message: errMsg}))
	// A list with no unique field renders no table: answer the notice alone.
	if data.ListTable == nil {
		if _, writeErr := w.Write([]byte(notifHTML)); writeErr != nil {
			return
		}
		return
	}
	tableHTML := renderer.renderComponent("list_table", listTable(data))
	if _, writeErr := w.Write([]byte(string(tableHTML) + string(notifHTML))); writeErr != nil {
		return
	}
}

// HandleConfigAddForm returns a GET handler for /config/add-form/<yang-path>/.
// It renders an overlay form with inputs for the list key, required, suggest, and unique fields.
// Required and suggest fields are resolved from the config tree for inherited defaults.
func HandleConfigAddForm(mgr *EditorManager, schema *config.Schema, renderer *Renderer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		username := GetUsernameFromRequest(r)
		if username == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		parsed, err := ParseURL(r)
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		listPath := parsed.Path
		if len(listPath) == 0 {
			http.Error(w, "path required", http.StatusBadRequest)
			return
		}

		schemaNode, walkErr := walkSchema(schema, listPath)
		if walkErr != nil {
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}

		listNode, ok := schemaNode.(*config.ListNode)
		if !ok {
			http.Error(w, "not a list", http.StatusBadRequest)
			return
		}

		listName := strings.ToUpper(listPath[len(listPath)-1][:1]) + listPath[len(listPath)-1][1:]
		keyless := listNode.KeyName == ""
		displayKey := listNode.DisplayKey
		workbench := workbenchAsked(r)
		heading := "New " + listName
		// The key input takes the first key value; a multi-leaf key's other
		// key leaves are posted as fields (below) and complete the address.
		keyLabel := listNode.FirstKeyLeafName()
		keyInputID := "field-" + formFieldID(keyLabel)
		if keyLabel == "" {
			keyLabel = "name"
			keyInputID = "field-name"
		}
		if workbench && len(listPath) == 2 && listPath[0] == "interface" && listPath[1] == "ethernet" {
			heading = "Add Interface"
			keyLabel = "Interface Name"
			keyInputID = "field-interface-name"
		}
		includeKeyField := workbench && listNode.KeyName != ""

		data := addFormData{
			AddURL: func() string {
				var tb textbuf.Buffer
				return tb.Str("/config/add/").Str(encodeConfigPath(listPath)).Byte('/').String()
			}(),
			ListName:        listName,
			Heading:         heading,
			KeyName:         listNode.FirstKeyLeafName(),
			KeyLabel:        keyLabel,
			KeyInputID:      keyInputID,
			Keyless:         keyless,
			DisplayKey:      displayKey,
			Workbench:       workbench,
			IncludeKeyField: includeKeyField,
		}

		// Resolve inherited defaults from parent context in the config tree.
		tree, err := mgr.viewTree(username)
		if err != nil {
			if cli.IsCorruptChangeFile(err) {
				writeConfigRecoveryError(w, r, renderer, mgr)
				return
			}
			http.Error(w, mgr.sessionRefusal(err).Error(), http.StatusInternalServerError)
			return
		}
		parentTree := resolveParentDefaults(tree, schema, listPath)

		// Track fields already added to avoid duplicates (required/suggest may overlap unique).
		seen := make(map[string]bool)

		// A multi-leaf key's other key leaves come first: the add handler reads
		// them into the entry's address. Each is optional, absent meaning its
		// YANG default.
		if listNode.HasMultiLeafKey() {
			for _, leaf := range listNode.KeyLeafNames()[1:] {
				seen[leaf] = true
				data.Fields = append(data.Fields, addFormField{
					Path:        leaf,
					Placeholder: resolveLeafDescription(listNode, leaf),
					Category:    "suggest",
				})
			}
		}

		for _, field := range collectRequiredFields(listNode) {
			seen[field] = true
			fieldLeaf := resolveListLeaf(listNode, field)
			data.Fields = append(data.Fields, addFormField{
				Path:           field,
				Placeholder:    resolveLeafDescription(listNode, field),
				Category:       "required",
				Inherited:      inheritedFieldValue(schema, listNode, parentTree, field),
				ConfigTemplate: fieldLeaf != nil && fieldLeaf.ConfigTemplate,
			})
		}

		for _, field := range collectSuggestFields(listNode) {
			if seen[field] {
				continue
			}
			seen[field] = true
			fieldLeaf := resolveListLeaf(listNode, field)
			data.Fields = append(data.Fields, addFormField{
				Path:           field,
				Placeholder:    resolveLeafDescription(listNode, field),
				Category:       "suggest",
				Inherited:      inheritedFieldValue(schema, listNode, parentTree, field),
				ConfigTemplate: fieldLeaf != nil && fieldLeaf.ConfigTemplate,
			})
		}

		for _, field := range collectUniqueFields(listNode) {
			if seen[field] {
				continue
			}
			fieldLeaf := resolveListLeaf(listNode, field)
			data.Fields = append(data.Fields, addFormField{
				Path:           field,
				Placeholder:    resolveLeafDescription(listNode, field),
				Category:       "unique",
				ConfigTemplate: fieldLeaf != nil && fieldLeaf.ConfigTemplate,
			})
		}

		html := renderer.renderComponent("add_form_overlay", addFormOverlay(data))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if _, writeErr := w.Write([]byte(html)); writeErr != nil {
			return
		}
	}
}

// resolveParentDefaults walks the config tree to find the parent context for a list path.
// For bgp/group/<name>/peer, it returns the group entry tree (inheritable defaults).
// For bgp/peer, it returns the bgp container tree (bgp-level defaults).
// Returns nil if no tree or path is too short. The walk is walkTree's, so a
// list entry address spans the segments the codec reads.
func resolveParentDefaults(tree *config.Tree, schema *config.Schema, listPath []string) *config.Tree {
	if tree == nil || len(listPath) < 2 {
		return nil
	}
	return walkTree(tree, schema, listPath[:len(listPath)-1])
}

// inheritedFieldValue is the value the add-entry overlay prefills for one
// field. It is the parent's value for that leaf, so the operator does not
// retype a setting the surrounding context already carries.
//
// A secret is masked (secret.go). The overlay posts what it holds.
// parseConfigFormFields (handler_config_form.go) reads the placeholder back as
// "not touched". The new entry then inherits nothing rather than the mask text.
func inheritedFieldValue(schema *config.Schema, listNode *config.ListNode, parentTree *config.Tree, field string) string {
	return maskLeafValue(schema, resolveListLeaf(listNode, field), resolveInheritedValue(parentTree, field))
}

// resolveInheritedValue looks up a slash-separated field path in a config tree.
// Returns the leaf value if found, empty string otherwise.
func resolveInheritedValue(tree *config.Tree, field string) string {
	if tree == nil {
		return ""
	}
	parts := strings.Split(field, "/")
	current := tree
	for i, part := range parts {
		if i == len(parts)-1 {
			val, exists := current.Get(part)
			if exists {
				return val
			}
			return ""
		}
		child := current.GetContainer(part)
		if child == nil {
			return ""
		}
		current = child
	}
	return ""
}

// addFieldSetPath answers the container path an add-form field is set under:
// the new entry's path, extended by the field's parent suffix (`timer/hold`
// sets `hold` under `timer`). It copies, so no field writes into path.
func addFieldSetPath(path []string, parentSuffix string) []string {
	setPath := slices.Clone(path)
	if parentSuffix != "" {
		setPath = append(setPath, strings.Split(parentSuffix, "/")...)
	}
	return setPath
}

// renameRefusal answers the operator error a refused form rename is sent back
// as. A refused destination key is one already, with its corrected `rename`
// as the fix; any other refusal (the destination exists, the entry is gone)
// gets the rename it refused and the form of the command that works.
func renameRefusal(err error, entryPath, dst []string) *opererr.Error {
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		return refusal
	}
	entry := strings.Join(entryPath, " ")
	return opererr.Wrap(err,
		"rename "+entry+" to "+strings.Join(dst, " ")+": the rename was refused",
		err.Error(),
		"rename "+entry+" to <a key this list does not hold>")
}
