// Design: docs/architecture/web-workbench-pages.md -- Services section pages
// Related: workbench_form.go -- Form component
// Related: page_ip_dns.go -- DNS form page (pattern reference)
// Related: page_system.go -- System pages (sibling)

package web

import (
	"html/template"

	"github.com/ze-software/ze/internal/component/config"
)

// --- Helper: read config values ---

// getConfigValue reads a leaf value from the config tree at the given
// slash-separated path. Returns empty string if the path does not exist.
func getConfigValue(tree *config.Tree, path string) string {
	if tree == nil {
		return ""
	}

	parts := splitConfigPath(path)
	current := tree
	for i, part := range parts {
		if i == len(parts)-1 {
			// Last segment: read as leaf
			if v, ok := current.Get(part); ok {
				return v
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

// splitConfigPath splits a slash-separated config path into segments.
func splitConfigPath(path string) []string {
	var parts []string
	start := 0
	for i := range path {
		if path[i] == '/' {
			if i > start {
				parts = append(parts, path[start:i])
			}
			start = i + 1
		}
	}
	if start < len(path) {
		parts = append(parts, path[start:])
	}
	return parts
}

// getConfigListItems returns server[] list entry names from a config tree path.
func getConfigListItems(tree *config.Tree, containerPath, listName string) []string {
	if tree == nil {
		return nil
	}
	parts := splitConfigPath(containerPath)
	current := tree
	for _, part := range parts {
		child := current.GetContainer(part)
		if child == nil {
			return nil
		}
		current = child
	}
	entries := current.GetListOrdered(listName)
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Key)
	}
	return names
}

// --- Services > SSH ---

// sshLoginModeLeaf is the leaf the login mode dropdown edits. The schema
// declares its modes, its default and its help, so the form reads them there
// rather than spelling them again (ai/rules/principles.md).
var sshLoginModeLeaf = struct {
	path []string
	leaf string
}{path: []string{segEnvironment, segSSH}, leaf: "login-mode"}

// sshLoginModeField answers the login mode dropdown: the modes the schema
// declares, the configured mode, and the schema's default, which the blank
// choice names because it is the mode a plain login opens in while the leaf is
// unset. The default is never the Value: the form submits the Value, so saving
// another field would configure it. With no schema, or no such leaf, the
// dropdown offers no mode rather than one the daemon would refuse.
func sshLoginModeField(tree *config.Tree, schema *config.Schema) WorkbenchFormField {
	field := WorkbenchFormField{
		Name:  sshLoginModeLeaf.leaf,
		Label: "Login Mode",
		Type:  fieldTypeDropdown,
		Value: getConfigValue(tree, "environment/ssh/login-mode"),
	}
	if schema == nil {
		return field
	}
	leaf := findLeafNode(schema, sshLoginModeLeaf.path, sshLoginModeLeaf.leaf)
	if leaf == nil {
		return field
	}
	field.Options = leaf.Enums
	field.Description = leaf.ShortHelp
	field.Default = leaf.Default
	return field
}

// buildSSHFormData constructs a WorkbenchFormData for the SSH service config.
// Fields match environment/ssh in ze-ssh-conf.yang.
func buildSSHFormData(tree *config.Tree, schema *config.Schema) WorkbenchFormData {
	return WorkbenchFormData{
		Title: "SSH Configuration",
		Fields: []WorkbenchFormField{
			{
				Name:        wbFormEnabledField,
				Label:       labelEnabled,
				Type:        wbFormToggleType,
				Value:       getConfigValue(tree, "environment/ssh/enabled"),
				Description: "Enable SSH server",
			},
			{
				Name:        wbFormServersField,
				Label:       labelListenEndpoints,
				Type:        wbFormListType,
				Items:       getConfigListItems(tree, "environment/ssh", "server"),
				Description: "SSH server listen endpoints",
			},
			{
				Name:        "host-key",
				Label:       "Host Key Path",
				Type:        wbFormTextType,
				Value:       getConfigValue(tree, "environment/ssh/host-key"),
				Description: "Path to SSH host key file (auto-generated if missing)",
			},
			{
				Name:        "idle-timeout",
				Label:       "Idle Timeout (seconds)",
				Type:        wbFormNumberType,
				Value:       getConfigValue(tree, "environment/ssh/idle-timeout"),
				Description: "Idle timeout in seconds (default 600)",
			},
			{
				Name:        "max-sessions",
				Label:       "Max Sessions",
				Type:        wbFormNumberType,
				Value:       getConfigValue(tree, "environment/ssh/max-sessions"),
				Description: "Maximum concurrent SSH sessions",
			},
			sshLoginModeField(tree, schema),
		},
		SaveURL:    "/config/form/environment/ssh/",
		DiscardURL: "/show/ssh/",
	}
}

// handleSSHPage renders the SSH service configuration form.
func handleSSHPage(renderer *Renderer, viewTree *config.Tree, schema *config.Schema) template.HTML {
	formData := buildSSHFormData(viewTree, schema)
	return renderConfigForm(renderer, formData, schema)
}

// --- Services > Web ---

// buildWebFormData constructs a WorkbenchFormData for the Web service config.
// Fields match environment/web in ze-web-conf.yang.
func buildWebFormData(tree *config.Tree) WorkbenchFormData {
	return WorkbenchFormData{
		Title: "Web Configuration",
		Fields: []WorkbenchFormField{
			{
				Name:        wbFormEnabledField,
				Label:       labelEnabled,
				Type:        wbFormToggleType,
				Value:       getConfigValue(tree, "environment/web/enabled"),
				Description: "Enable web interface",
			},
			{
				Name:        wbFormServersField,
				Label:       labelListenEndpoints,
				Type:        wbFormListType,
				Items:       getConfigListItems(tree, "environment/web", "server"),
				Description: "Web server listen endpoints",
			},
			{
				Name:        "insecure",
				Label:       "Insecure Mode",
				Type:        wbFormToggleType,
				Value:       getConfigValue(tree, "environment/web/insecure"),
				Description: "Disable authentication (forces host to 127.0.0.1)",
			},
		},
		SaveURL:    "/config/form/environment/web/",
		DiscardURL: "/show/web/",
	}
}

// handleWebServicePage renders the Web service configuration form.
func handleWebServicePage(renderer *Renderer, viewTree *config.Tree, schema *config.Schema) template.HTML {
	formData := buildWebFormData(viewTree)
	return renderConfigForm(renderer, formData, schema)
}

// --- Services > Telemetry ---

// buildTelemetryFormData constructs a WorkbenchFormData for the Telemetry config.
// Fields match telemetry/prometheus in ze-telemetry-conf.yang.
func buildTelemetryFormData(tree *config.Tree) WorkbenchFormData {
	return WorkbenchFormData{
		Title: "Telemetry Configuration",
		Fields: []WorkbenchFormField{
			{
				Name:        wbFormEnabledField,
				Label:       labelEnabled,
				Type:        wbFormToggleType,
				Value:       getConfigValue(tree, "telemetry/prometheus/enabled"),
				Description: "Enable Prometheus metrics endpoint",
			},
			{
				Name:        wbFormServersField,
				Label:       labelListenEndpoints,
				Type:        wbFormListType,
				Items:       getConfigListItems(tree, "telemetry/prometheus", "server"),
				Description: "Prometheus listen endpoints",
			},
			{
				Name:        "path",
				Label:       "Metrics Path",
				Type:        wbFormTextType,
				Value:       getConfigValue(tree, "telemetry/prometheus/path"),
				Description: "HTTP path for metrics endpoint (default /metrics)",
			},
			{
				Name:        "basic-auth-enabled",
				Label:       "Basic Auth Enabled",
				Type:        wbFormToggleType,
				Value:       getConfigValue(tree, "telemetry/prometheus/basic-auth/enabled"),
				Description: "Require HTTP Basic Authentication for metrics and health endpoints",
			},
			{
				Name:        "basic-auth-realm",
				Label:       "Basic Auth Realm",
				Type:        wbFormTextType,
				Value:       getConfigValue(tree, "telemetry/prometheus/basic-auth/realm"),
				Description: "HTTP Basic Authentication realm (default ze prometheus)",
			},
			{
				Name:        "basic-auth-username",
				Label:       "Basic Auth Username",
				Type:        wbFormTextType,
				Value:       getConfigValue(tree, "telemetry/prometheus/basic-auth/username"),
				Description: "HTTP Basic Authentication username",
			},
			{
				Name:        "basic-auth-password",
				Label:       "Basic Auth Password Hash",
				Type:        wbFormPasswordType,
				Value:       getConfigValue(tree, "telemetry/prometheus/basic-auth/password"),
				Description: "Bcrypt-hashed password. Use plaintext-password to set a new value.",
			},
			{
				Name:        "basic-auth-plaintext-password",
				Label:       "Basic Auth New Password",
				Type:        wbFormPasswordType,
				Value:       getConfigValue(tree, "telemetry/prometheus/basic-auth/plaintext-password"),
				Description: "Write-only password that is hashed on commit and not persisted",
			},
			{
				Name:        "netdata-enabled",
				Label:       "Netdata OS Collectors",
				Type:        wbFormToggleType,
				Value:       getConfigValue(tree, "telemetry/prometheus/netdata/enabled"),
				Description: "Enable Netdata-compatible OS collector metrics",
			},
			{
				Name:        "netdata-prefix",
				Label:       "Netdata Metric Prefix",
				Type:        wbFormTextType,
				Value:       getConfigValue(tree, "telemetry/prometheus/netdata/prefix"),
				Description: "Metric prefix for Netdata-compatible OS collectors only",
			},
			{
				Name:        "netdata-interval",
				Label:       "Netdata Sampling Interval",
				Type:        wbFormNumberType,
				Value:       getConfigValue(tree, "telemetry/prometheus/netdata/interval"),
				Description: "Netdata-compatible OS collector sampling interval in seconds (1-60)",
			},
			{
				Name:        "netdata-collectors",
				Label:       "Netdata Collector Overrides",
				Type:        wbFormListType,
				Items:       getConfigListItems(tree, "telemetry/prometheus/netdata", "collector"),
				Description: "Per-Netdata-collector enable and interval overrides",
			},
		},
		SaveURL:    "/config/form/telemetry/prometheus/",
		DiscardURL: "/show/telemetry/",
	}
}

// handleTelemetryPage renders the Telemetry service configuration form.
func handleTelemetryPage(renderer *Renderer, viewTree *config.Tree, schema *config.Schema) template.HTML {
	formData := buildTelemetryFormData(viewTree)
	return renderConfigForm(renderer, formData, schema)
}

// --- Services > TACACS ---

// buildTACACSFormData constructs a WorkbenchFormData for the TACACS config.
// Fields match system/authentication/tacacs in ze-tacacs-conf.yang.
func buildTACACSFormData(tree *config.Tree) WorkbenchFormData {
	return WorkbenchFormData{
		Title: "TACACS+ Configuration",
		Fields: []WorkbenchFormField{
			{
				Name:        wbFormServersField,
				Label:       "TACACS+ Servers",
				Type:        wbFormListType,
				Items:       getConfigListItems(tree, "system/authentication/tacacs", "server"),
				Description: "TACACS+ servers, tried in configured order. Set each server's source-address on its entry page (for example /show/system/authentication/tacacs/server/<address>/).",
			},
			{
				Name:        wbFormTimeoutField,
				Label:       "Timeout (seconds)",
				Type:        wbFormNumberType,
				Value:       getConfigValue(tree, "system/authentication/tacacs/timeout"),
				Description: "Per-server connection timeout in seconds (1-300, default 5)",
			},
			{
				Name:        "authorization",
				Label:       "Authorization",
				Type:        wbFormToggleType,
				Value:       getConfigValue(tree, "system/authentication/tacacs/authorization"),
				Description: "Enable per-command TACACS+ authorization",
			},
			{
				Name:        "accounting",
				Label:       "Accounting",
				Type:        wbFormToggleType,
				Value:       getConfigValue(tree, "system/authentication/tacacs/accounting"),
				Description: "Enable command execution accounting",
			},
		},
		SaveURL:    "/config/form/system/authentication/tacacs/",
		DiscardURL: "/show/tacacs/",
	}
}

// handleTACACSPage renders the TACACS+ service configuration form.
func handleTACACSPage(renderer *Renderer, viewTree *config.Tree, schema *config.Schema) template.HTML {
	formData := buildTACACSFormData(viewTree)
	return renderConfigForm(renderer, formData, schema)
}

// --- Services > MCP ---

// mcpAuthModeLeaf is the leaf whose enumeration the auth-mode dropdown offers.
// The schema declares the modes, so the form reads them there rather than
// spelling them again (ai/rules/principles.md).
var mcpAuthModeLeaf = struct {
	path []string
	leaf string
}{path: []string{segEnvironment, "mcp"}, leaf: leafAuthMode}

// mcpAuthModes answers the auth modes the schema declares for the MCP form.
//
// It answers nil when the schema is absent or the leaf carries no enumeration.
// A dropdown with no mode leaves the operator only the blank choice, which is the
// closed answer: an unread schema MUST NOT publish a mode the daemon would then
// refuse (ai/rules/principles.md).
func mcpAuthModes(schema *config.Schema) []string {
	if schema == nil {
		return nil
	}
	leaf := findLeafNode(schema, mcpAuthModeLeaf.path, mcpAuthModeLeaf.leaf)
	if leaf == nil {
		return nil
	}
	return leaf.Enums
}

// buildMCPFormData constructs a WorkbenchFormData for the MCP config.
// Fields match environment/mcp in ze-mcp-conf.yang. Sensitive fields
// (token, TLS key) use the password type for masking.
func buildMCPFormData(tree *config.Tree, schema *config.Schema) WorkbenchFormData {
	return WorkbenchFormData{
		Title: "MCP Configuration",
		Fields: []WorkbenchFormField{
			{
				Name:        wbFormEnabledField,
				Label:       labelEnabled,
				Type:        wbFormToggleType,
				Value:       getConfigValue(tree, "environment/mcp/enabled"),
				Description: "Enable MCP server",
			},
			{
				Name:        "bind-remote",
				Label:       "Bind Remote",
				Type:        wbFormToggleType,
				Value:       getConfigValue(tree, "environment/mcp/bind-remote"),
				Description: "Allow binding to non-loopback addresses",
			},
			{
				Name:        leafAuthMode,
				Label:       "Auth Mode",
				Type:        fieldTypeDropdown,
				Value:       getConfigValue(tree, "environment/mcp/auth-mode"),
				Options:     mcpAuthModes(schema),
				Description: "Authentication strategy",
			},
			{
				Name:        "secret",
				Label:       "Secret",
				Type:        wbFormPasswordType,
				Value:       getConfigValue(tree, "environment/mcp/secret"),
				Description: "Shared secret for auth-mode=secret (sensitive)",
			},
			{
				Name:        wbFormServersField,
				Label:       labelListenEndpoints,
				Type:        wbFormListType,
				Items:       getConfigListItems(tree, "environment/mcp", "server"),
				Description: "MCP server listen endpoints",
			},
			{
				Name:        "identities",
				Label:       "Identities",
				Type:        wbFormListType,
				Items:       getConfigListItems(tree, "environment/mcp", "identity"),
				Description: "Per-identity secret entries (auth-mode=secret-list)",
			},
			{
				Name:        "oauth-authorization-server",
				Label:       "OAuth Authorization Server",
				Type:        wbFormTextType,
				Value:       getConfigValue(tree, "environment/mcp/oauth/authorization-server"),
				Description: "HTTPS URL of the authorization server",
			},
			{
				Name:        "oauth-source-address",
				Label:       "OAuth Source Address",
				Type:        wbFormTextType,
				Value:       getConfigValue(tree, "environment/mcp/oauth/source-address"),
				Description: "Outbound source address for OAuth requests: IP address, auto, or listener (required when authorization-server is set unless source-listener is set)",
			},
			{
				Name:        "oauth-source-listener",
				Label:       "OAuth Source Listener",
				Type:        wbFormTextType,
				Value:       getConfigValue(tree, "environment/mcp/oauth/source-listener"),
				Description: "Optional environment mcp server listener name to reuse as the OAuth outbound source address (mutually exclusive with source-address)",
			},
			{
				Name:        "oauth-audience",
				Label:       "OAuth Audience",
				Type:        wbFormTextType,
				Value:       getConfigValue(tree, "environment/mcp/oauth/audience"),
				Description: "Canonical URL identifying this MCP endpoint",
			},
			{
				Name:        "tls-cert",
				Label:       "TLS Certificate Path",
				Type:        wbFormTextType,
				Value:       getConfigValue(tree, "environment/mcp/tls/cert"),
				Description: "Path to PEM-encoded certificate file",
			},
			{
				Name:        "tls-key",
				Label:       "TLS Key Path",
				Type:        wbFormPasswordType,
				Value:       getConfigValue(tree, "environment/mcp/tls/key"),
				Description: "Path to PEM-encoded private key file (sensitive)",
			},
		},
		SaveURL:    "/config/form/environment/mcp/",
		DiscardURL: "/show/mcp/",
	}
}

// handleMCPPage renders the MCP service configuration form.
func handleMCPPage(renderer *Renderer, viewTree *config.Tree, schema *config.Schema) template.HTML {
	formData := buildMCPFormData(viewTree, schema)
	return renderConfigForm(renderer, formData, schema)
}

// --- Services > Looking Glass ---

// lgAuthModeLeaf is the leaf whose enumeration the LG auth-mode dropdown offers.
var lgAuthModeLeaf = struct {
	path []string
	leaf string
}{path: []string{segEnvironment, "looking-glass"}, leaf: leafAuthMode}

// lgAuthModes answers the auth modes the schema declares for the looking-glass form.
func lgAuthModes(schema *config.Schema) []string {
	if schema == nil {
		return nil
	}
	leaf := findLeafNode(schema, lgAuthModeLeaf.path, lgAuthModeLeaf.leaf)
	if leaf == nil {
		return nil
	}
	return leaf.Enums
}

// buildLookingGlassFormData constructs a WorkbenchFormData for the LG config.
// Fields match environment/looking-glass in ze-lg-conf.yang.
func buildLookingGlassFormData(tree *config.Tree, schema *config.Schema) WorkbenchFormData {
	return WorkbenchFormData{
		Title: "Looking Glass Configuration",
		Fields: []WorkbenchFormField{
			{
				Name:        wbFormEnabledField,
				Label:       labelEnabled,
				Type:        wbFormToggleType,
				Value:       getConfigValue(tree, "environment/looking-glass/enabled"),
				Description: "Enable looking glass",
			},
			{
				Name:        wbFormServersField,
				Label:       labelListenEndpoints,
				Type:        wbFormListType,
				Items:       getConfigListItems(tree, "environment/looking-glass", "server"),
				Description: "Looking glass listen endpoints. Each entry serves HTTPS unless it says tls false",
			},
			{
				Name:        leafAuthMode,
				Label:       "Auth Mode",
				Type:        fieldTypeDropdown,
				Value:       getConfigValue(tree, "environment/looking-glass/auth-mode"),
				Options:     lgAuthModes(schema),
				Description: "Authentication mode (open, secret, or user; required when enabled)",
			},
			{
				Name:        "secret",
				Label:       "Secret",
				Type:        wbFormPasswordType,
				Value:       getConfigValue(tree, "environment/looking-glass/secret"),
				Description: "Shared secret for auth-mode=secret (sensitive)",
			},
		},
		SaveURL:    "/config/form/environment/looking-glass/",
		DiscardURL: "/show/lg/",
	}
}

// handleLookingGlassPage renders the Looking Glass service configuration form.
func handleLookingGlassPage(renderer *Renderer, viewTree *config.Tree, schema *config.Schema) template.HTML {
	formData := buildLookingGlassFormData(viewTree, schema)
	return renderConfigForm(renderer, formData, schema)
}

// --- Services > API ---

// buildAPIFormData constructs a WorkbenchFormData for the API config.
// Fields match environment/api-server in ze-api-conf.yang. Sensitive fields
// (token, TLS key) use the password type for masking.
func buildAPIFormData(tree *config.Tree) WorkbenchFormData {
	return WorkbenchFormData{
		Title: "API Configuration",
		Fields: []WorkbenchFormField{
			{
				Name:        wbFormTokenField,
				Label:       labelBearerToken,
				Type:        wbFormPasswordType,
				Value:       getConfigValue(tree, "environment/api-server/token"),
				Description: "Bearer token for API authentication (sensitive)",
			},
			{
				Name:        "rest-enabled",
				Label:       "REST Enabled",
				Type:        wbFormToggleType,
				Value:       getConfigValue(tree, "environment/api-server/rest/enabled"),
				Description: "Enable REST API server",
			},
			{
				Name:        "rest-servers",
				Label:       "REST Listen Endpoints",
				Type:        wbFormListType,
				Items:       getConfigListItems(tree, "environment/api-server/rest", "server"),
				Description: "REST API listen endpoints",
			},
			{
				Name:        "rest-cors-origin",
				Label:       "CORS Allowed Origin",
				Type:        wbFormTextType,
				Value:       getConfigValue(tree, "environment/api-server/rest/cors-origin"),
				Description: "CORS allowed origin (empty disables CORS headers)",
			},
			{
				Name:        "grpc-enabled",
				Label:       "gRPC Enabled",
				Type:        wbFormToggleType,
				Value:       getConfigValue(tree, "environment/api-server/grpc/enabled"),
				Description: "Enable gRPC API server",
			},
			{
				Name:        "grpc-servers",
				Label:       "gRPC Listen Endpoints",
				Type:        wbFormListType,
				Items:       getConfigListItems(tree, "environment/api-server/grpc", "server"),
				Description: "gRPC API listen endpoints",
			},
			{
				Name:        "grpc-tls-cert",
				Label:       "gRPC TLS Certificate",
				Type:        wbFormTextType,
				Value:       getConfigValue(tree, "environment/api-server/grpc/tls-cert"),
				Description: "Path to TLS certificate file for gRPC",
			},
			{
				Name:        "grpc-tls-key",
				Label:       "gRPC TLS Key",
				Type:        wbFormPasswordType,
				Value:       getConfigValue(tree, "environment/api-server/grpc/tls-key"),
				Description: "Path to TLS private key file for gRPC (sensitive)",
			},
		},
		SaveURL:    "/config/form/environment/api-server/",
		DiscardURL: "/show/api/",
	}
}

// handleAPIPage renders the API service configuration form.
func handleAPIPage(renderer *Renderer, viewTree *config.Tree, schema *config.Schema) template.HTML {
	formData := buildAPIFormData(viewTree)
	return renderConfigForm(renderer, formData, schema)
}

// leafAuthMode is the auth-mode leaf of a service block.
const leafAuthMode = "auth-mode"

// fieldTypeDropdown is the form field type that offers a fixed choice.
const fieldTypeDropdown = "dropdown"
