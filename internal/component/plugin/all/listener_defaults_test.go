// Design: docs/architecture/config/yang-config-design.md -- a use of a grouping can refine its nodes

package all

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
)

// shippedListener is one ze:listener list: the module that declares it and the
// endpoint the module refines. "" is a leaf the module gives no default.
type shippedListener struct {
	module, ip, port string
}

// shippedListenerDefaults holds every zt:listener list of the shipped modules.
var shippedListenerDefaults = map[string]shippedListener{
	"web":                                 {"ze-web-conf", "0.0.0.0", "3443"},
	"ssh":                                 {"ze-ssh-conf", "0.0.0.0", "2222"},
	"gnmi":                                {"ze-gnmi-conf", "0.0.0.0", "9339"},
	"mcp":                                 {"ze-mcp-conf", "127.0.0.1", "8080"},
	"looking-glass":                       {"ze-lg-conf", "0.0.0.0", "8443"},
	"api-server-rest":                     {"ze-rest-conf", "127.0.0.1", "8081"},
	"api-server-grpc":                     {"ze-grpc-conf", "127.0.0.1", "50051"},
	"prometheus":                          {"ze-telemetry-conf", "127.0.0.1", "9273"},
	"l2tp":                                {"ze-l2tp-conf", "0.0.0.0", "1701"},
	"bmp":                                 {"ze-bmp-conf", "0.0.0.0", "11019"},
	"bus-hub":                             {"ze-plugin-conf", "", ""},
	"service-as112-ipv4-anycast-listener": {"ze-as112-conf", "192.175.48.1", "53"},
	"service-as112-ipv6-anycast-listener": {"ze-as112-conf", "2620:4f:8000::1", "53"},
	"service-dns-resolver-listener":       {"ze-dns-resolver-conf", "", "53"},
	"service-geodns-listener":             {"ze-geodns-conf", "127.0.0.1", "5300"},
}

// TestShippedListenersResolveTheirRefinedDefaults reads every ze:listener list
// of the linked schema. A pinned service the schema does not hold passes only
// when a feature tag gates its module and this build left the module out.
//
// VALIDATES: the default a module refines is the one the daemon and ze doctor
// read, for each shipped listener.
// PREVENTS: a listener whose refine is lost or whose default moved unnoticed,
// a new listener service nobody listed here, and a service that left the
// schema while its module is still linked.
func TestShippedListenersResolveTheirRefinedDefaults(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	checked := make(map[string]bool)
	for _, service := range config.DiscoverListenerServices(schema) {
		if !service.ServerList {
			continue
		}
		want, listed := shippedListenerDefaults[service.Name]
		if !assert.True(t, listed, "ze:listener service %s has no row in shippedListenerDefaults", service.Name) {
			continue
		}
		assert.Equal(t, want.ip, service.DefaultIP, "%s ip", service.Name)
		assert.Equal(t, want.port, service.DefaultPort, "%s port", service.Name)
		checked[service.Name] = true
	}
	require.NotEmpty(t, checked, "the linked schema holds no listener list")

	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	linked := resolved.ModuleNames()
	gated := gatedYANGModules(t, repoRoot(t))
	for name, want := range shippedListenerDefaults {
		if checked[name] {
			continue
		}
		if slices.Contains(linked, want.module) {
			t.Errorf("%s is linked and the schema holds no ze:listener list named %s", want.module, name)
			continue
		}
		if gated[want.module] == "" {
			t.Errorf("%s is not linked, and no feature tag leaves it out, so %s was not checked", want.module, name)
		}
	}
}

// TestShippedDNSTransportsRefineTheirPort reads the two DNS transports that
// share one grouping.
//
// VALIDATES: each use of dns-transport holds its own port default.
// PREVENTS: one transport's port written into the shared grouping.
func TestShippedDNSTransportsRefineTheirPort(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	checked := 0
	for _, service := range []string{"service/geodns", "service/as112"} {
		if _, err := schema.Lookup(service); err != nil {
			continue // This build leaves the service out.
		}
		checked++
		assert.Equal(t, "853", config.SchemaDefault(schema, service+"/tls/listen-port"), service)
		assert.Equal(t, "443", config.SchemaDefault(schema, service+"/doh/listen-port"), service)
		assert.Equal(t, "/dns-query", config.SchemaDefault(schema, service+"/doh/path"), service)
	}
	if checked == 0 {
		t.Skip("neither geodns nor as112 is in this build")
	}
}
