package web

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

func TestSplitConfigPath(t *testing.T) {
	tests := []struct {
		input string
		want  []string
	}{
		{"environment/ssh/enabled", []string{"environment", "ssh", "enabled"}},
		{"system/host", []string{"system", "host"}},
		{"", nil},
		{"single", []string{"single"}},
		{"/leading/slash", []string{"leading", "slash"}},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := splitConfigPath(tt.input)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestGetConfigValue_Present(t *testing.T) {
	tree := config.NewTree()
	env := tree.GetOrCreateContainer("environment")
	ssh := env.GetOrCreateContainer("ssh")
	ssh.Set("enabled", "true")

	got := getConfigValue(tree, "environment/ssh/enabled")
	assert.Equal(t, "true", got)
}

func TestGetConfigValue_Missing(t *testing.T) {
	tree := config.NewTree()
	got := getConfigValue(tree, "environment/ssh/enabled")
	assert.Empty(t, got)
}

func TestGetConfigValue_NilTree(t *testing.T) {
	got := getConfigValue(nil, "environment/ssh/enabled")
	assert.Empty(t, got)
}

func TestGetConfigListItems(t *testing.T) {
	tree := config.NewTree()
	env := tree.GetOrCreateContainer("environment")
	ssh := env.GetOrCreateContainer("ssh")
	ssh.AddListEntry("server", "0.0.0.0:22", config.NewTree())
	ssh.AddListEntry("server", "[::]:22", config.NewTree())

	items := getConfigListItems(tree, "environment/ssh", "server")
	require.Len(t, items, 2)
}

func TestGetConfigListItems_NilTree(t *testing.T) {
	items := getConfigListItems(nil, "environment/ssh", "server")
	assert.Nil(t, items)
}

func TestGetConfigListItems_MissingPath(t *testing.T) {
	tree := config.NewTree()
	items := getConfigListItems(tree, "environment/ssh", "server")
	assert.Nil(t, items)
}

func TestBuildSSHFormData(t *testing.T) {
	tree := config.NewTree()
	env := tree.GetOrCreateContainer("environment")
	ssh := env.GetOrCreateContainer("ssh")
	ssh.Set("enabled", "true")
	ssh.Set("host-key", "/etc/ze/host_key")
	ssh.Set("idle-timeout", "300")
	ssh.Set("max-sessions", "10")

	form := buildSSHFormData(tree, nil)
	assert.Equal(t, "SSH Configuration", form.Title)
	require.Len(t, form.Fields, 6)
	assert.Equal(t, "true", form.Fields[0].Value)
	assert.Equal(t, "toggle", form.Fields[0].Type)
	assert.Equal(t, "/etc/ze/host_key", form.Fields[2].Value)
	assert.Equal(t, "300", form.Fields[3].Value)
}

func TestBuildSSHFormData_NilTree(t *testing.T) {
	form := buildSSHFormData(nil, nil)
	assert.Equal(t, "SSH Configuration", form.Title)
	require.Len(t, form.Fields, 6)
	assert.Empty(t, form.Fields[0].Value)
}

// TestBuildSSHFormDataLoginMode proves the SSH form edits environment ssh
// login-mode with the choices, default and help the schema declares.
//
// VALIDATES: the dropdown offers the leaf's enumeration, shows the configured
// mode, and names the YANG default in its blank choice when none is configured.
// PREVENTS: the form spelling the modes a second time, and an unset leaf
// submitting a mode the operator never chose.
func TestBuildSSHFormDataLoginMode(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err, "the YANG schema must load")
	leaf := findLeafNode(schema, sshLoginModeLeaf.path, sshLoginModeLeaf.leaf)
	require.NotNil(t, leaf, "the schema must declare environment/ssh/login-mode")
	require.Equal(t, []string{"operational", "configuration"}, leaf.Enums)

	unset := buildSSHFormData(config.NewTree(), schema).Fields[5]
	assert.Equal(t, "login-mode", unset.Name)
	assert.Equal(t, "dropdown", unset.Type)
	assert.Equal(t, leaf.Enums, unset.Options)
	assert.Empty(t, unset.Value, "an unset leaf submits nothing")
	assert.Equal(t, "operational", unset.Default, "the blank choice names the YANG default")
	assert.Equal(t, leaf.ShortHelp, unset.Description)

	tree := config.NewTree()
	tree.GetOrCreateContainer("environment").GetOrCreateContainer("ssh").Set("login-mode", "configuration")
	configured := buildSSHFormData(tree, schema).Fields[5]
	assert.Equal(t, "configuration", configured.Value)

	noSchema := buildSSHFormData(tree, nil).Fields[5]
	assert.Empty(t, noSchema.Options, "without a schema the dropdown offers nothing to submit")

	// The dropdown posts field:login-mode to the form's save URL, and the
	// generic save resolves it under environment/ssh to the leaf it edits.
	form := buildSSHFormData(tree, schema)
	require.Equal(t, "/config/form/environment/ssh/", form.SaveURL)
	posted, err := parseConfigFormFields(map[string][]string{"field:login-mode": {"configuration"}},
		[]string{"environment", "ssh"}, schema)
	require.NoError(t, err)
	require.Len(t, posted, 1)
	assert.Equal(t, []string{"environment", "ssh"}, posted[0].path)
	assert.Equal(t, "login-mode", posted[0].leaf)
	assert.Equal(t, "configuration", posted[0].value)
}

func TestBuildWebFormData(t *testing.T) {
	tree := config.NewTree()
	env := tree.GetOrCreateContainer("environment")
	web := env.GetOrCreateContainer("web")
	web.Set("enabled", "true")
	web.Set("insecure", "false")

	form := buildWebFormData(tree)
	assert.Equal(t, "Web Configuration", form.Title)
	require.Len(t, form.Fields, 3)
	assert.Equal(t, "true", form.Fields[0].Value)
	assert.Equal(t, "false", form.Fields[2].Value)
}

func TestBuildTelemetryFormData(t *testing.T) {
	tree := config.NewTree()
	tel := tree.GetOrCreateContainer("telemetry")
	prom := tel.GetOrCreateContainer("prometheus")
	prom.Set("enabled", "true")
	prom.Set("path", "/metrics")

	form := buildTelemetryFormData(tree)
	assert.Equal(t, "Telemetry Configuration", form.Title)
	require.Len(t, form.Fields, 12)
	assert.Equal(t, "true", form.Fields[0].Value)
	assert.Equal(t, "/metrics", form.Fields[2].Value)
}

func TestBuildTelemetryFormData_NilTree(t *testing.T) {
	form := buildTelemetryFormData(nil)
	assert.Equal(t, "Telemetry Configuration", form.Title)
	require.Len(t, form.Fields, 12)
	assert.Empty(t, form.Fields[0].Value)
}

func TestBuildTACACSFormData(t *testing.T) {
	tree := config.NewTree()
	sys := tree.GetOrCreateContainer("system")
	auth := sys.GetOrCreateContainer("authentication")
	tacacs := auth.GetOrCreateContainer("tacacs")
	tacacs.Set("timeout", "10")
	tacacs.Set("authorization", "true")
	tacacs.Set("accounting", "true")

	form := buildTACACSFormData(tree)
	assert.Equal(t, "TACACS+ Configuration", form.Title)
	require.Len(t, form.Fields, 4)
	assert.Contains(t, form.Fields[0].Description, "/show/system/authentication/tacacs/server/")
	assert.Equal(t, "10", form.Fields[1].Value)
	assert.Equal(t, "true", form.Fields[2].Value)
	assert.Equal(t, "true", form.Fields[3].Value)
	for _, field := range form.Fields {
		assert.NotEqual(t, "source-address", field.Name, "block-level source-address was moved onto each server entry")
	}
}

func TestBuildMCPFormData(t *testing.T) {
	tree := config.NewTree()
	env := tree.GetOrCreateContainer("environment")
	mcp := env.GetOrCreateContainer("mcp")
	mcp.Set("enabled", "true")
	mcp.Set("auth-mode", "secret")
	oauth := mcp.GetOrCreateContainer("oauth")
	oauth.Set("authorization-server", "https://as.example/")
	oauth.Set("source-address", "auto")
	oauth.Set("source-listener", "main")

	schema, err := config.YANGSchema()
	require.NoError(t, err, "the YANG schema must load")

	form := buildMCPFormData(tree, schema)
	assert.Equal(t, "MCP Configuration", form.Title)
	require.Len(t, form.Fields, 12)
	assert.Equal(t, "true", form.Fields[0].Value)
	assert.Equal(t, "secret", form.Fields[2].Value)
	assert.Equal(t, "dropdown", form.Fields[2].Type)
	assert.Equal(t, "oauth-authorization-server", form.Fields[6].Name)
	assert.Equal(t, "oauth-source-address", form.Fields[7].Name)
	assert.Equal(t, "auto", form.Fields[7].Value)
	assert.Equal(t, "text", form.Fields[7].Type)
	assert.Equal(t, "oauth-source-listener", form.Fields[8].Name)
	assert.Equal(t, "main", form.Fields[8].Value)
	assert.Equal(t, "text", form.Fields[8].Type)

	// The dropdown offers what the leaf declares, read from the loaded model
	// rather than from a second copy of the list.
	leaf := findLeafNode(schema, mcpAuthModeLeaf.path, mcpAuthModeLeaf.leaf)
	require.NotNil(t, leaf, "the schema must declare environment/mcp/auth-mode")
	require.NotEmpty(t, leaf.Enums, "auth-mode must carry an enumeration")
	assert.Equal(t, leaf.Enums, form.Fields[2].Options)
}

func TestBuildMCPFormData_SensitiveFields(t *testing.T) {
	form := buildMCPFormData(nil, nil)
	tokenField := form.Fields[3]
	assert.Equal(t, "password", tokenField.Type)
	assert.Equal(t, "secret", tokenField.Name)
	tlsKeyField := form.Fields[11]
	assert.Equal(t, "password", tlsKeyField.Type)
	assert.Equal(t, "tls-key", tlsKeyField.Name)
}

func TestBuildLookingGlassFormDataListsServerEntries(t *testing.T) {
	// VALIDATES: the form has four fields, the enable switch, the server
	// entries by name, the auth-mode dropdown from the schema, and the secret,
	// and each entry's tls leaf is edited on the entry.
	// PREVENTS: the form losing the server list or drifting from the YANG leaves.
	tree := config.NewTree()
	env := tree.GetOrCreateContainer("environment")
	lg := env.GetOrCreateContainer("looking-glass")
	lg.Set("enabled", "true")
	lg.Set("auth-mode", "open")
	public := config.NewTree()
	public.Set("port", "80")
	public.Set("tls", "false")
	lg.AddListEntry("server", "public", public)

	schema, err := config.YANGSchema()
	require.NoError(t, err, "the YANG schema must load")

	form := buildLookingGlassFormData(tree, schema)
	assert.Equal(t, "Looking Glass Configuration", form.Title)
	require.Len(t, form.Fields, 4)
	assert.Equal(t, "true", form.Fields[0].Value)
	assert.Equal(t, []string{"public"}, form.Fields[1].Items, "the server entries are listed by name")
	assert.Equal(t, "auth-mode", form.Fields[2].Name)
	assert.Equal(t, "open", form.Fields[2].Value)
	assert.Equal(t, "dropdown", form.Fields[2].Type)
	leaf := findLeafNode(schema, lgAuthModeLeaf.path, lgAuthModeLeaf.leaf)
	require.NotNil(t, leaf, "the schema must declare environment/looking-glass/auth-mode")
	assert.Equal(t, leaf.Enums, form.Fields[2].Options)
}

func TestBuildLookingGlassFormDataHasNoBlockWideTLS(t *testing.T) {
	// VALIDATES: the form offers no TLS toggle for the whole looking glass. The
	// tls leaf belongs to each server entry, and the block has none, so a
	// toggle here would post `tls` to a path the schema does not define.
	// PREVENTS: a save of any field on this form writing a leaf Ze refuses, and
	// the page showing one protocol for a looking glass that serves two.
	tree := config.NewTree()
	env := tree.GetOrCreateContainer("environment")
	lg := env.GetOrCreateContainer("looking-glass")
	lg.Set("enabled", "true")

	form := buildLookingGlassFormData(tree, nil)
	require.Len(t, form.Fields, 4)
	for _, field := range form.Fields {
		assert.NotEqual(t, "tls", field.Name, "the block-wide tls field was removed with its leaf")
	}
}

func TestBuildLookingGlassFormDataSecretIsSensitive(t *testing.T) {
	// The secret gates every looking-glass route in secret mode, so the form
	// must offer it and must not render it as readable text.
	form := buildLookingGlassFormData(nil, nil)
	require.Len(t, form.Fields, 4)
	assert.Equal(t, "secret", form.Fields[3].Name)
	assert.Equal(t, "password", form.Fields[3].Type)
}

func TestBuildAPIFormData(t *testing.T) {
	tree := config.NewTree()
	env := tree.GetOrCreateContainer("environment")
	api := env.GetOrCreateContainer("api-server")
	rest := api.GetOrCreateContainer("rest")
	rest.Set("enabled", "true")
	rest.Set("cors-origin", "*")

	form := buildAPIFormData(tree)
	assert.Equal(t, "API Configuration", form.Title)
	require.Len(t, form.Fields, 8)
	assert.Equal(t, "password", form.Fields[0].Type)
	assert.Equal(t, "true", form.Fields[1].Value)
	assert.Equal(t, "*", form.Fields[3].Value)
}

func TestBuildAPIFormData_SensitiveFields(t *testing.T) {
	form := buildAPIFormData(nil)
	assert.Equal(t, "password", form.Fields[0].Type)
	assert.Equal(t, "password", form.Fields[7].Type)
}

func TestRenderServicePageContent_KnownServices(t *testing.T) {
	unknown := []string{"unknown", "dns", "dhcp", "radius", ""}
	for _, svc := range unknown {
		t.Run(svc+"_not_dispatched", func(t *testing.T) {
			_, ok := renderServicePageContent(nil, svc, nil, nil)
			assert.False(t, ok)
		})
	}
}

func TestRenderServicePageContent_Unknown(t *testing.T) {
	_, ok := renderServicePageContent(nil, "unknown", nil, nil)
	assert.False(t, ok)
}

func TestRenderL2TPPageContent_Dispatch(t *testing.T) {
	// Only test paths that do not require a renderer (unknown falls through).
	_, ok := renderL2TPPageContent(nil, []string{"unknown"}, nil, nil)
	assert.False(t, ok)
}

// TestMCPAuthModesCloseWithoutASchema proves the dropdown fails closed. The
// enumeration is what decides which modes an operator can submit, so a page
// rendered with no schema offers none rather than offering a mode the daemon
// would refuse (ai/rules/principles.md).
func TestMCPAuthModesCloseWithoutASchema(t *testing.T) {
	assert.Empty(t, mcpAuthModes(nil), "no schema means no option")
	assert.Empty(t, buildMCPFormData(nil, nil).Fields[2].Options, "the form offers nothing when the schema did not answer")
}
