// Design: docs/architecture/web-interface.md -- Leaf set/delete and Workbench form save handlers
// Overview: handler_config.go -- Config tree view handlers
// Related: fragment.go -- HTMX fragment helpers (form field collection)

package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// configDefaultValue is the special form value meaning "delete leaf and
// revert to YANG default".
const configDefaultValue = "__default__"

// handleConfigSet returns a POST handler for /config/set/<yang-path>/.
// It extracts the authenticated username from the request context, parses
// the form body for "leaf" (field name) and "value" (new value), and calls
// mgr.SetValue. For TypeBool leaves (checkboxes), the presence of the field
// is treated as "true" and absence as "false".
//
// On success, redirects one level up in the path hierarchy.
// On validation error from SetValue, returns an error notification.
// HTMX requests receive HX-Redirect instead of an HTTP redirect.
func handleConfigSet(mgr *EditorManager, schema *config.Schema, renderer *Renderer) http.HandlerFunc {
	return HandleConfigSetWithAuthorizer(mgr, schema, renderer, nil)
}

// HandleConfigSetWithAuthorizer returns a POST handler for /config/set/<yang-path>/
// that enforces profile-based RBAC before mutating the user's draft.
func HandleConfigSetWithAuthorizer(mgr *EditorManager, schema *config.Schema, renderer *Renderer, authorizer aaa.Authorizer) http.HandlerFunc {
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
		if !authorizeWebConfigMutation(w, r, authorizer, username, webCommandConfigSet) {
			return
		}

		parsed, err := ParseURL(r)
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		path := parsed.Path

		r.Body = http.MaxBytesReader(w, r.Body, formBodyLimitForPath(schema, path, false))

		if err := r.ParseForm(); err != nil {
			http.Error(w, fmt.Sprintf("parse form: %v", err), http.StatusBadRequest)
			return
		}

		leaf := r.FormValue("leaf")
		if leaf == "" {
			http.Error(w, "missing leaf field name", http.StatusBadRequest)
			return
		}

		if err := ValidatePathSegments([]string{leaf}); err != nil {
			http.Error(w, "invalid leaf name", http.StatusBadRequest)
			return
		}

		value := r.FormValue("value")
		if r.FormValue("collection") == boolTrue {
			handleGraphicalValues(w, r, mgr, schema, renderer, authorizer, username, path, leaf)
			return
		}

		// configDefaultValue means "delete this leaf, revert to YANG default".
		// Deliberately DeleteValue, not the schema-aware DeleteByPath used by
		// /config/delete/: this is the SET endpoint and "leaf" is unchecked form
		// input, so DeleteByPath would let `leaf=peer&value=__default__` erase a
		// whole list here. Reverting a leaf to its default is exactly a leaf op.
		if value == configDefaultValue {
			if err := mgr.DeleteValue(username, path, leaf); err != nil {
				errPath := textbuf.Join(append(path, leaf), "/")
				if renderer != nil {
					WriteOOBError(w, renderer, errPath, err.Error(), http.StatusBadRequest)
				} else {
					http.Error(w, fmt.Sprintf("delete value: %v", err), http.StatusBadRequest)
				}
				return
			}
		} else {
			// For boolean leaves, normalize to "true"/"false".
			// Toggle buttons send value=true/false explicitly.
			// HTML checkboxes send the field only when checked (legacy path).
			if isBoolLeaf(schema, path, leaf) {
				if value == boolTrue || value == "1" || value == "on" {
					value = boolTrue
				} else {
					value = boolFalse
				}
			}

			// A refusal names the value it refused, and this one is a value the
			// operator typed into a form. maskSecretInMessage (secret.go) is
			// what keeps a credential out of the three messages below: each
			// reaches the browser as an error fragment and as a toast.
			leafNode := findLeafNode(schema, path, leaf)
			if leafNode != nil && leafNode.ConfigTemplate {
				value = normalizeTemplateBrowserText(value)
			}

			// Validate YANG type for the leaf.
			if leafNode != nil {
				if valErr := config.ValidateValue(leafNode.Type, value); valErr != nil {
					errPath := textbuf.Join(append(path, leaf), "/")
					message := maskSecretInMessage(leafNode, valErr.Error(), value)
					if renderer != nil {
						WriteOOBError(w, renderer, errPath, message, http.StatusBadRequest)
					} else {
						opErr := opererr.New(
							message,
							"the submitted value for "+leaf+" does not match the YANG type",
							"enter a valid value for "+leaf+" and save again",
						)
						http.Error(w, opErr.Error(), http.StatusBadRequest)
					}
					return
				}
			}

			// Check unique constraints for inline table edits.
			var uniqueErr string
			mgr.ReadTree(username, func(tree *config.Tree) {
				uniqueErr = validateUniqueOnSet(tree, schema, path, leaf, value)
			})
			if uniqueErr != "" {
				errPath := textbuf.Join(append(path, leaf), "/")
				message := maskSecretInMessage(leafNode, uniqueErr, value)
				if renderer != nil {
					WriteOOBError(w, renderer, errPath, message, http.StatusConflict)
				} else {
					opErr := opererr.New(
						message,
						"the submitted value for "+leaf+" conflicts with another entry",
						"choose a distinct value for "+leaf+" and save again",
					)
					http.Error(w, opErr.Error(), http.StatusConflict)
				}
				return
			}

			// A value the schema refuses is refused here, at set, with the
			// refusal's problem, why and root-form fix (EditorManager.SetValue).
			if err := mgr.SetValue(username, path, leaf, value); err != nil {
				errPath := textbuf.Join(append(path, leaf), "/")
				message := maskSecretInMessage(leafNode, refusalMessage(err), value)
				if renderer != nil {
					WriteOOBError(w, renderer, errPath, message, http.StatusBadRequest)
				} else {
					var setMsg textbuf.Buffer
					opErr := opererr.New(
						setMsg.Str("set value: ").Str(message).String(),
						"the submitted change to "+leaf+" was refused",
						"correct the value for "+leaf+" and save again",
					)
					http.Error(w, opErr.Error(), http.StatusBadRequest)
				}
				return
			}
		}

		// HTMX requests: return re-rendered field + OOB commit bar.
		if r.Header.Get("HX-Request") == htmxRequestTrue || r.Header.Get("X-Requested-With") == "fetch" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")

			// Re-render the field with updated value.
			if renderer != nil {
				effectiveValue := value
				if value == configDefaultValue {
					effectiveValue = ""
				}
				leafNode := findLeafNode(schema, path, leaf)
				if leafNode != nil {
					if leafNode.ConfigTemplate && value != configDefaultValue {
						mgr.ReadTree(username, func(tree *config.Tree) {
							if subtree := walkTree(tree, schema, path); subtree != nil {
								effectiveValue, _ = subtree.Get(leaf)
							}
						})
					}
					field := buildFieldMetaWithSchemaFromLeaf(schema, leaf, leafNode, effectiveValue, encodeConfigPath(path))
					fieldHTML := renderer.RenderField(field)
					if _, writeErr := w.Write([]byte(fieldHTML)); writeErr != nil {
						return
					}
				}
			}

			// OOB commit bar with change count.
			count := mgr.ChangeCount(username)
			oob := renderer.renderComponent("oob_save_ok", oobSaveOK(saveOK(r, authorizer, count)))
			if _, writeErr := w.Write([]byte(oob)); writeErr != nil {
				return
			}
			return
		}

		redirectBackOneLevel(w, r, path)
	}
}

type configFormField struct {
	path   []string
	leaf   string
	value  string
	delete bool
}

// HandleConfigFormWithAuthorizer returns a POST handler for Workbench form
// saves and enforces the same RBAC command as /config/set/.
func HandleConfigFormWithAuthorizer(mgr *EditorManager, schema *config.Schema, renderer *Renderer, authorizer aaa.Authorizer) http.HandlerFunc {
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
		if !authorizeWebConfigMutation(w, r, authorizer, username, webCommandConfigSet) {
			return
		}

		parsed, err := ParseURL(r)
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, formBodyLimitForPath(schema, parsed.Path, true))
		if err := r.ParseForm(); err != nil {
			http.Error(w, fmt.Sprintf("parse form: %v", err), http.StatusBadRequest)
			return
		}

		fields, fieldErr := parseConfigFormFields(r.PostForm, parsed.Path, schema)
		if fieldErr != nil {
			if renderer != nil {
				WriteOOBError(w, renderer, "config form", fieldErr.Error(), http.StatusBadRequest)
			} else {
				http.Error(w, fieldErr.Error(), http.StatusBadRequest)
			}
			return
		}
		// One save is one edit: ApplyFormEdits holds the session lock across
		// every field, so the review diff never renders half a save. Cleared
		// fields delete through DeleteValue (not the schema-aware DeleteByPath),
		// which is correct here: parseConfigFormFields resolves every entry
		// through findLeafNode, so f.leaf is provably a leaf.
		if refused, setErr := mgr.ApplyFormEdits(username, fields); setErr != nil {
			errPath := textbuf.Join(append(refused.path, refused.leaf), "/")
			refusedLeaf := findLeafNode(schema, refused.path, refused.leaf)
			message := maskSecretInMessage(refusedLeaf, refusalMessage(setErr), refused.value)
			if renderer != nil {
				WriteOOBError(w, renderer, errPath, message, http.StatusBadRequest)
			} else {
				http.Error(w, message, http.StatusBadRequest)
			}
			return
		}

		if r.Header.Get("HX-Request") == htmxRequestTrue {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			oob := renderer.renderComponent("oob_save_ok", oobSaveOK(saveOK(r, authorizer, mgr.ChangeCount(username))))
			if _, writeErr := w.Write([]byte(oob)); writeErr != nil {
				return
			}
			return
		}

		htmxRedirect(w, r, backToRefererOrShow(r))
	}
}

func parseConfigFormFields(form map[string][]string, basePath []string, schema *config.Schema) ([]configFormField, error) {
	fields := make([]configFormField, 0, len(form))
	for key, values := range form {
		if !strings.HasPrefix(key, "field:") || len(values) == 0 {
			continue
		}
		fieldPath := strings.TrimPrefix(key, "field:")
		path, leaf, leafNode, resolveErr := resolveConfigFormField(schema, basePath, fieldPath)
		if resolveErr != nil {
			return nil, resolveErr
		}
		fullPath := append(append([]string{}, path...), leaf)

		raw := lastFormValue(values)
		var value string
		if leafNode.ConfigTemplate {
			value = normalizeTemplateBrowserText(raw)
			if strings.TrimSpace(value) == "" {
				fields = append(fields, configFormField{path: path, leaf: leaf, delete: true})
				continue
			}
		} else {
			value = strings.TrimSpace(raw)
			// A secret input is prefilled with the display placeholder. Two
			// producers write it: maskSecretLeaf (secret.go), where the schema node
			// is in hand, and the masked tree renderPageContent
			// (workbench_pages.go) hands a purpose-built page. Posting it back
			// means the operator did not touch the field. It is neither an edit nor
			// a delete. Without this the stored secret would be overwritten with
			// the placeholder text. EditorManager.untouchedSecret guards the same
			// value again where the edit is applied, and the two must stay in step.
			if value == config.SecretDataPlaceholder {
				continue
			}
			// A blank value unsets the leaf, a boolean one included: it is the
			// "not set" choice of the form (formFieldBlankLabel), and reading it as
			// false would configure a setting the operator did not choose.
			if value == "" {
				fields = append(fields, configFormField{path: path, leaf: leaf, delete: true})
				continue
			}
		}
		if leafNode.Type == config.TypeBool {
			value = normalizeBoolFormValue(value)
		}
		if valErr := config.ValidateValue(leafNode.Type, value); valErr != nil {
			// The refusal quotes the value the form posted, and this form posts
			// secrets. maskSecretInMessage (secret.go) is why one that fails
			// validation is not published back to the browser.
			return nil, fmt.Errorf("invalid %s: %s", textbuf.Join(fullPath, "/"),
				maskSecretInMessage(leafNode, valErr.Error(), value))
		}
		fields = append(fields, configFormField{path: path, leaf: leaf, value: value})
	}
	// The form arrives as a map, whose order Go randomizes. Sorting by path
	// gives the fields one order, so a field the editor refuses stops the save
	// at the same place every time and the fields before it are a known set.
	slices.SortFunc(fields, compareConfigFormFields)
	return fields, nil
}

// compareConfigFormFields orders two form fields by their path, then by leaf.
func compareConfigFormFields(a, b configFormField) int {
	if c := slices.Compare(a.path, b.path); c != 0 {
		return c
	}
	return strings.Compare(a.leaf, b.leaf)
}

func resolveConfigFormField(schema *config.Schema, basePath []string, fieldPath string) ([]string, string, *config.LeafNode, error) {
	parts, err := decodeConfigPath(fieldPath)
	if err != nil {
		return nil, "", nil, fmt.Errorf("invalid config form field %q: %w", fieldPath, err)
	}
	fullPath := append(append([]string{}, basePath...), parts...)
	if len(fullPath) == 0 {
		return nil, "", nil, fmt.Errorf("config form field %q has no leaf", fieldPath)
	}
	path := append([]string{}, fullPath[:len(fullPath)-1]...)
	leaf := fullPath[len(fullPath)-1]
	if leafNode := findLeafNode(schema, path, leaf); leafNode != nil {
		return path, leaf, leafNode, nil
	}
	if strings.Contains(fieldPath, "/") {
		return nil, "", nil, fmt.Errorf("config form field %q is not a leaf", textbuf.Join(fullPath, "/"))
	}
	flattened, leafNode := resolveFlattenedFormField(schema, basePath, fieldPath)
	if leafNode == nil {
		return nil, "", nil, fmt.Errorf("config form field %q is not a leaf", textbuf.Join(fullPath, "/"))
	}
	return flattened[:len(flattened)-1], flattened[len(flattened)-1], leafNode, nil
}

func resolveFlattenedFormField(schema *config.Schema, basePath []string, fieldName string) ([]string, *config.LeafNode) {
	baseNode, err := walkSchema(schema, basePath)
	if err != nil {
		return nil, nil
	}
	getter, ok := baseNode.(schemaGetter)
	if !ok {
		return nil, nil
	}
	tokens := strings.Split(fieldName, "-")
	suffix, leaf := resolveFlattenedFromNode(getter, tokens)
	if leaf == nil {
		return nil, nil
	}
	fullPath := append(append([]string{}, basePath...), suffix...)
	return fullPath, leaf
}

func resolveFlattenedFromNode(node schemaGetter, tokens []string) ([]string, *config.LeafNode) {
	for end := len(tokens); end >= 1; end-- {
		name := strings.Join(tokens[:end], "-")
		child := node.Get(name)
		if child == nil {
			continue
		}
		if end == len(tokens) {
			if leaf, ok := child.(*config.LeafNode); ok {
				return []string{name}, leaf
			}
			continue
		}
		getter, ok := child.(schemaGetter)
		if !ok {
			continue
		}
		rest, leaf := resolveFlattenedFromNode(getter, tokens[end:])
		if leaf != nil {
			return append([]string{name}, rest...), leaf
		}
	}
	return nil, nil
}

func lastFormValue(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[len(values)-1]
}

func normalizeBoolFormValue(value string) string {
	if value == boolTrue || value == "1" || value == "on" {
		return boolTrue
	}
	return boolFalse
}

// backToRefererOrShow answers the page the form was on, without the prefix of
// the mount r reached. A browser names that page in the Referer header, so it is
// used only when that mount serves it. Otherwise the answer is the first page.
func backToRefererOrShow(r *http.Request) string {
	ref := r.Referer()
	if ref == "" {
		return showPathPrefix
	}
	u, err := url.Parse(ref)
	if err != nil {
		return showPathPrefix
	}
	if mount, prefixed := prefixedMountFrom(r); prefixed {
		page, below := mount.pagePath(u.EscapedPath())
		if !below {
			return showPathPrefix
		}
		return page
	}
	// isSameOriginPath is the single guard for every request-derived redirect
	// target (see auth.go). The inline check this replaced rejected "//host" but
	// not "/\host", which several browsers normalize to "//host" -- the exact
	// case the shared guard exists to catch.
	if !isSameOriginPath(u.Path) {
		return showPathPrefix
	}
	return u.Path
}

// handleConfigDelete returns a POST handler for /config/delete/<yang-path>/.
// It extracts the authenticated username, parses the form body for "leaf",
// and calls mgr.DeleteByPath to remove whatever the schema says lives there.
//
// On success, redirects one level up. HTMX support mirrors handleConfigSet.
func handleConfigDelete(mgr *EditorManager) http.HandlerFunc {
	return HandleConfigDeleteWithAuthorizer(mgr, nil)
}

// HandleConfigDeleteWithAuthorizer returns a POST handler for /config/delete/<yang-path>/
// that enforces profile-based RBAC before mutating the user's draft.
func HandleConfigDeleteWithAuthorizer(mgr *EditorManager, authorizer aaa.Authorizer) http.HandlerFunc {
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
		if !authorizeWebConfigMutation(w, r, authorizer, username, webCommandConfigDelete) {
			return
		}

		parsed, err := ParseURL(r)
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		path := parsed.Path

		var deleteSchema *config.Schema
		if mgr != nil {
			deleteSchema = mgr.schema
		}
		r.Body = http.MaxBytesReader(w, r.Body, formBodyLimitForPath(deleteSchema, path, false))

		if err := r.ParseForm(); err != nil {
			http.Error(w, fmt.Sprintf("parse form: %v", err), http.StatusBadRequest)
			return
		}

		leaf := r.FormValue("leaf")
		if leaf == "" {
			http.Error(w, "missing leaf field name", http.StatusBadRequest)
			return
		}

		if err := ValidatePathSegments([]string{leaf}); err != nil {
			http.Error(w, "invalid leaf name", http.StatusBadRequest)
			return
		}

		// Schema-aware: "leaf" is whatever the UI addressed -- a leaf, a
		// container, a whole list, or (the list-table delete button) one list
		// entry key. DeleteValue can only remove a scalar leaf: Tree.Delete
		// early-returns for anything held in t.lists, so a peer delete returned
		// "path not found" and the browser silently swallowed it.
		if err := mgr.DeleteByPath(username, path, leaf); err != nil {
			var tb textbuf.Buffer
			tb.Str("delete ").Join(path, " ")
			if len(path) > 0 {
				tb.Byte(' ')
			}
			tb.Str(leaf).Str(": ").Err(err)
			http.Error(w, tb.String(), http.StatusBadRequest)
			return
		}

		redirectBackOneLevel(w, r, path)
	}
}
