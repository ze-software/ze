package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"

	"github.com/ze-software/ze/internal/component/config"
)

// workbenchDropdown is one page whose form draws a dropdown, with a text field
// of the same form an operator can save beside it.
type workbenchDropdown struct {
	page      string // workbench path segment of the page
	container string // config path the form edits
	leaf      string // the leaf the dropdown edits
	blank     string // text of the blank choice
	other     string // config path of the other field, under container
	otherName string // form name of the other field
	value     string // a value for the other field
}

func workbenchDropdowns() []workbenchDropdown {
	return []workbenchDropdown{
		{
			page: segMCP, container: "environment/mcp",
			leaf: leafAuthMode, blank: "not set",
			other: "oauth/audience", otherName: "oauth-audience", value: "https://mcp.example/",
		},
		{
			page: segLG, container: "environment/looking-glass",
			leaf: leafAuthMode, blank: "not set",
			other: "secret", otherName: "secret", value: "lg-shared-value",
		},
		{
			page: segSSH, container: "environment/ssh",
			leaf: "login-mode", blank: "not set (default operational)",
			other: "host-key", otherName: "host-key", value: "/etc/ze/host-key",
		},
	}
}

// dropdownOptions answers the option elements of the select with the given id.
func dropdownOptions(t *testing.T, page, id string) []*html.Node {
	t.Helper()
	selectNode := finderElement(t, parseFinderHTML(t, page), "id", id)
	require.Equal(t, "select", selectNode.Data)
	var options []*html.Node
	for node := range selectNode.ChildNodes() {
		if node.Type == html.ElementNode {
			options = append(options, node)
		}
	}
	require.NotEmpty(t, options, "the dropdown must draw at least the blank choice")
	return options
}

// hasAttr reports whether the element carries the attribute, a boolean one
// such as selected or disabled included.
func hasAttr(node *html.Node, name string) bool {
	return slices.ContainsFunc(node.Attr, func(attr html.Attribute) bool { return attr.Key == name })
}

// browserForm answers what a browser posts for the untouched form of a page,
// and the URL it posts to. It holds every named control: a select gives the
// option marked selected, and the first option when none is marked.
func browserForm(t *testing.T, page string) (string, url.Values) {
	t.Helper()
	form := finderElement(t, parseFinderHTML(t, page), "class", "wb-form-post")
	post := url.Values{}
	for node := range form.Descendants() {
		name := finderAttr(node, "name")
		if node.Type != html.ElementNode || name == "" || hasAttr(node, "disabled") {
			continue
		}
		switch node.Data {
		case "input":
			if finderAttr(node, "type") == "checkbox" && !hasAttr(node, "checked") {
				continue
			}
			post.Add(name, finderAttr(node, "value"))
		case "select":
			var choice *html.Node
			for option := range node.ChildNodes() {
				if option.Type == html.ElementNode && (choice == nil || hasAttr(option, "selected")) {
					choice = option
				}
			}
			require.NotNil(t, choice, "the select %s must draw a choice", name)
			post.Add(name, finderAttr(choice, "value"))
		}
	}
	return finderAttr(form, "action"), post
}

// workbenchFormSession is one operator with an empty configuration, who opens
// workbench pages and saves their forms.
type workbenchFormSession struct {
	mgr    *EditorManager
	schema *config.Schema
	render func(page ...string) string
	save   func(saveURL string, form url.Values)
}

func newWorkbenchFormSession(t *testing.T) workbenchFormSession {
	t.Helper()
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	configPath := filepath.Join(t.TempDir(), "test.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(""), 0o600))
	mgr := NewEditorManager(testConfigStore(t, configPath), configPath, schema, testEditorFactory(), testEditSessionFactory())
	t.Cleanup(func() { require.NoError(t, mgr.Close()) })
	handler := HandleConfigFormWithAuthorizer(mgr, schema, renderer, nil)

	return workbenchFormSession{
		mgr:    mgr,
		schema: schema,
		render: func(page ...string) string {
			tree := mgr.snapshotTree("alice")
			if tree == nil {
				tree = config.NewTree()
			}
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/"+strings.Join(page, "/")+"/", http.NoBody)
			content, handled := renderPageContent(renderer, req, page, tree, schema, nil, nil, nil, nil)
			require.True(t, handled, "the workbench must serve the page")
			return string(content)
		},
		save: func(saveURL string, form url.Values) {
			req := postConfigRequest(t, saveURL, form, "alice")
			req.Header.Set("HX-Request", "true")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		},
	}
}

// TestWorkbenchDropdownSavesOnlyWhatTheOperatorChose drives every page that
// draws a dropdown through the page and the form save. Each save posts the
// whole form, as a browser does.
//
// VALIDATES: an unset dropdown shows a blank "not set" choice, a save of
// another field stages that field alone, a configured value survives a save,
// and choosing the blank deletes it.
// PREVENTS: a setting configured without the operator knowing. With no blank
// choice the browser submitted the first option (auth-mode secret), and the
// SSH page submitted the schema default as if it had been chosen. The toggles
// of the same forms submitted false.
func TestWorkbenchDropdownSavesOnlyWhatTheOperatorChose(t *testing.T) {
	for _, tc := range workbenchDropdowns() {
		t.Run(tc.page, func(t *testing.T) {
			session := newWorkbenchFormSession(t)
			fieldID, fieldName := "field-"+tc.leaf, "field:"+tc.leaf
			leafPath := tc.container + "/" + tc.leaf
			leaf := findLeafNode(session.schema, splitConfigPath(tc.container), tc.leaf)
			require.NotNil(t, leaf)

			unset := session.render(tc.page)
			options := dropdownOptions(t, unset, fieldID)
			assert.Equal(t, tc.blank, finderText(options[0]))
			offered := make([]string, 0, len(options))
			for _, option := range options {
				offered = append(offered, finderAttr(option, "value"))
			}
			assert.Equal(t, append([]string{""}, leaf.Enums...), offered)

			// The operator fills another field and saves the page.
			saveURL, form := browserForm(t, unset)
			form.Set("field:"+tc.otherName, tc.value)
			session.save(saveURL, form)
			tree := session.mgr.snapshotTree("alice")
			assert.Equal(t, tc.value, getConfigValue(tree, tc.container+"/"+tc.other))
			assert.Empty(t, getConfigValue(tree, leafPath), "an untouched dropdown must configure nothing")
			assert.Equal(t, 1, session.mgr.ChangeCount("alice"), "the save must stage the changed field alone")

			// The operator chooses the last value, and a later untouched save keeps it.
			chosen := leaf.Enums[len(leaf.Enums)-1]
			form.Set(fieldName, chosen)
			session.save(saveURL, form)
			_, configured := browserForm(t, session.render(tc.page))
			require.Equal(t, chosen, configured.Get(fieldName))
			session.save(saveURL, configured)
			assert.Equal(t, chosen, getConfigValue(session.mgr.snapshotTree("alice"), leafPath))

			// Choosing the blank clears the setting, as emptying a text field does.
			configured.Set(fieldName, finderAttr(options[0], "value"))
			session.save(saveURL, configured)
			assert.Empty(t, getConfigValue(session.mgr.snapshotTree("alice"), leafPath), "the blank choice must delete the setting")
		})
	}
}

// workbenchToggle is one toggle of a workbench form.
type workbenchToggle struct {
	page  string // workbench path segment of the page
	name  string // field name on the form
	path  string // config path of the leaf
	blank string // text of the blank choice
}

// checkWorkbenchToggle drives one toggle through its three states, saving the
// whole form each time as a browser does.
func checkWorkbenchToggle(t *testing.T, tc workbenchToggle) {
	t.Helper()
	session := newWorkbenchFormSession(t)
	page := session.render(tc.page)
	options := dropdownOptions(t, page, "field-"+tc.name)
	require.Len(t, options, 3)
	assert.Equal(t, tc.blank, finderText(options[0]))

	saveURL, form := browserForm(t, page)
	session.save(saveURL, form)
	assert.Equal(t, 0, session.mgr.ChangeCount("alice"), "saving an untouched page must stage nothing")

	for _, chosen := range []string{"false", "true"} {
		form.Set("field:"+tc.name, chosen)
		session.save(saveURL, form)
		assert.Equal(t, chosen, getConfigValue(session.mgr.snapshotTree("alice"), tc.path))
		assert.Equal(t, 1, session.mgr.ChangeCount("alice"), "the save must stage the toggle alone")

		_, configured := browserForm(t, session.render(tc.page))
		require.Equal(t, chosen, configured.Get("field:"+tc.name), "the page must show the configured value")
		session.save(saveURL, configured)
		assert.Equal(t, chosen, getConfigValue(session.mgr.snapshotTree("alice"), tc.path))
	}

	form.Set("field:"+tc.name, finderAttr(options[0], "value"))
	session.save(saveURL, form)
	assert.Empty(t, getConfigValue(session.mgr.snapshotTree("alice"), tc.path), "the blank choice must delete the setting")
}

// TestWorkbenchToggleHasThreeStates drives every toggle of the service pages.
// TestL2TPToggleHasThreeStates covers the L2TP page, which has a build tag.
//
// VALIDATES: an unset toggle names the YANG default and stages nothing, an
// explicit false and an explicit true are stored, and the blank clears either.
// PREVENTS: saving a page configuring "false" for each toggle nobody set, which
// stopped the Netdata collectors, whose default is true.
func TestWorkbenchToggleHasThreeStates(t *testing.T) {
	const offByDefault, onByDefault = "not set (default false)", "not set (default true)"
	for _, tc := range []workbenchToggle{
		{page: segSSH, name: "enabled", path: "environment/ssh/enabled", blank: offByDefault},
		{page: segWeb, name: "enabled", path: "environment/web/enabled", blank: offByDefault},
		{page: segWeb, name: "insecure", path: "environment/web/insecure", blank: offByDefault},
		{page: segTelemetry, name: "enabled", path: "telemetry/prometheus/enabled", blank: offByDefault},
		{page: segTelemetry, name: "basic-auth-enabled", path: "telemetry/prometheus/basic-auth/enabled", blank: offByDefault},
		{page: segTelemetry, name: "netdata-enabled", path: "telemetry/prometheus/netdata/enabled", blank: onByDefault},
		{page: segTACACS, name: "authorization", path: "system/authentication/tacacs/authorization", blank: offByDefault},
		{page: segTACACS, name: "accounting", path: "system/authentication/tacacs/accounting", blank: offByDefault},
		{page: segMCP, name: "enabled", path: "environment/mcp/enabled", blank: offByDefault},
		{page: segMCP, name: "bind-remote", path: "environment/mcp/bind-remote", blank: offByDefault},
		{page: segLG, name: "enabled", path: "environment/looking-glass/enabled", blank: offByDefault},
		{page: segAPI, name: "rest-enabled", path: "environment/api-server/rest/enabled", blank: offByDefault},
		{page: segAPI, name: "grpc-enabled", path: "environment/api-server/grpc/enabled", blank: offByDefault},
	} {
		t.Run(tc.page+"/"+tc.name, func(t *testing.T) { checkWorkbenchToggle(t, tc) })
	}
}

// TestEnumEditorBlankClearsTheSetting posts the blank choice the config
// editor's enumeration control draws, through the handler it posts to.
//
// VALIDATES: the blank choice deletes a configured enumeration.
// PREVENTS: the blank posting an empty value, which the enumeration check
// refuses, so an operator could not return the leaf to its default.
func TestEnumEditorBlankClearsTheSetting(t *testing.T) {
	session := newWorkbenchFormSession(t)
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	handler := handleConfigSet(session.mgr, session.schema, renderer)
	post := func(value string) *httptest.ResponseRecorder {
		req := postConfigRequest(t, "/config/set/environment/ssh/", url.Values{"leaf": {"login-mode"}, "value": {value}}, "alice")
		req.Header.Set("HX-Request", "true")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	set := post("configuration")
	require.Equal(t, http.StatusOK, set.Code, set.Body.String())
	require.Equal(t, "configuration", getConfigValue(session.mgr.snapshotTree("alice"), "environment/ssh/login-mode"))

	leaf := findLeafNode(session.schema, []string{"environment", "ssh"}, "login-mode")
	require.NotNil(t, leaf)
	field := buildFieldMetaFromLeaf("login-mode", leaf, "configuration", "environment/ssh")
	blank := dropdownOptions(t, string(renderer.RenderField(field)), fieldInputID(field.Path, field.Leaf))[0]

	cleared := post(finderAttr(blank, "value"))
	require.Equal(t, http.StatusOK, cleared.Code, cleared.Body.String())
	assert.Empty(t, getConfigValue(session.mgr.snapshotTree("alice"), "environment/ssh/login-mode"))
}

// TestWorkbenchDropdownKeepsAValueTheSchemaDoesNotOffer verifies a configured
// value outside the options is still the one the browser submits.
//
// VALIDATES: the configured value is drawn and selected.
// PREVENTS: the blank choice standing in for it, so that saving another field
// deletes the setting.
func TestWorkbenchDropdownKeepsAValueTheSchemaDoesNotOffer(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)

	page := string(renderer.renderComponent("workbench_form", workbenchForm(WorkbenchFormData{
		SaveURL: "/save",
		Fields: []WorkbenchFormField{
			{Name: "mode", Label: "Mode", Type: fieldTypeDropdown, Value: "retired", Options: []string{"a", "b"}},
		},
	})))
	_, form := browserForm(t, page)
	assert.Equal(t, "retired", form.Get("field:mode"))
}
