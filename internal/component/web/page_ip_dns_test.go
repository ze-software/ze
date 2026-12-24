package web

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestDNSFormData_Build verifies DNS form data construction from config tree.
func TestDNSFormData_Build(t *testing.T) {
	tree := config.NewTree()
	system := tree.GetOrCreateContainer("system")
	system.AddListEntry("name-server", "8.8.8.8", config.NewTree())
	dns := system.GetOrCreateContainer("dns")
	dns.Set("resolv-conf-path", "/etc/resolv.conf")
	dns.Set("timeout", "3")
	dns.Set("cache-size", "5000")
	dns.Set("cache-ttl", "600")

	data := buildDNSFormData(tree)
	require.Len(t, data.Servers, 1)
	assert.Equal(t, "8.8.8.8", data.Servers[0])
	assert.Equal(t, "/etc/resolv.conf", data.ResolvConfPath)
	assert.Equal(t, "3", data.Timeout)
	assert.Equal(t, "5000", data.CacheSize)
	assert.Equal(t, "600", data.CacheTTL)
}

// TestDNSFormData_Defaults verifies that an unset setting stays empty: the form
// submits every field, so a default shown here would be saved.
func TestDNSFormData_Defaults(t *testing.T) {
	data := buildDNSFormData(nil)
	assert.Empty(t, data.Servers)
	assert.Empty(t, data.CacheSize)
	assert.Empty(t, data.ResolvConfPath)
}

// TestDNSFormData_EmptyTree verifies the same for a tree with no DNS section.
func TestDNSFormData_EmptyTree(t *testing.T) {
	tree := config.NewTree()
	data := buildDNSFormData(tree)
	assert.Empty(t, data.Servers)
	assert.Empty(t, data.CacheSize)
}

// TestDNSWorkbenchForm_Fields verifies the form field construction.
func TestDNSWorkbenchForm_Fields(t *testing.T) {
	data := dNSFormData{
		Servers:        []string{"8.8.8.8", "1.1.1.1"},
		ResolvConfPath: "/etc/resolv.conf",
		Timeout:        "3",
		CacheSize:      "2000",
		CacheTTL:       "600",
	}

	form := buildDNSWorkbenchForm(data)
	assert.Equal(t, "DNS Configuration", form.Title)
	assert.Equal(t, "/config/form/", form.SaveURL)
	require.Len(t, form.Fields, 5)

	assert.Equal(t, "resolv-conf-path", form.Fields[0].Name)
	assert.Equal(t, "system/dns/resolv-conf-path", form.Fields[0].Path)
	assert.Equal(t, "text", form.Fields[0].Type)
	assert.Equal(t, "/etc/resolv.conf", form.Fields[0].Value)

	assert.Equal(t, "timeout", form.Fields[1].Name)
	assert.Equal(t, "number", form.Fields[1].Type)
	assert.Equal(t, "3", form.Fields[1].Value)

	assert.Equal(t, "cache-size", form.Fields[2].Name)
	assert.Equal(t, "number", form.Fields[2].Type)
	assert.Equal(t, "2000", form.Fields[2].Value)

	assert.Equal(t, "cache-ttl", form.Fields[3].Name)
	assert.Equal(t, "number", form.Fields[3].Type)
	assert.Equal(t, "600", form.Fields[3].Value)

	assert.Equal(t, "servers", form.Fields[4].Name)
	assert.Equal(t, "list", form.Fields[4].Type)
	assert.Equal(t, []string{"8.8.8.8", "1.1.1.1"}, form.Fields[4].Items)
}

// TestDNSPageSavesOnlyWhatTheOperatorChose drives the page and the form save as
// a browser does.
//
// VALIDATES: a save of the untouched page stages nothing, and a configured
// cache size is shown, survives a save and is deleted when it is emptied.
// PREVENTS: a save of any DNS field that configures the default cache size.
//
// MUTATION: give buildDNSFormData a CacheSize of "10000" for an unset leaf.
func TestDNSPageSavesOnlyWhatTheOperatorChose(t *testing.T) {
	const field, path = "field:system/dns/cache-size", "system/dns/cache-size"
	session := newWorkbenchFormSession(t)
	saveURL, form := browserForm(t, session.render("ip", segDNS))
	require.True(t, form.Has(field), "%v", form)
	session.save(saveURL, form)
	assert.Equal(t, 0, session.mgr.ChangeCount("alice"), "saving an untouched page must stage nothing")

	form.Set(field, "2000")
	session.save(saveURL, form)
	_, configured := browserForm(t, session.render("ip", segDNS))
	require.Equal(t, "2000", configured.Get(field))
	session.save(saveURL, configured)
	assert.Equal(t, "2000", getConfigValue(session.mgr.snapshotTree("alice"), path))

	form.Set(field, "")
	session.save(saveURL, form)
	assert.Empty(t, getConfigValue(session.mgr.snapshotTree("alice"), path))
}

// TestNameServerListOtherReaders proves the web DNS page reads system
// name-server list keys in operator-written order whether or not
// source-address is set on each entry, and notes where source-address is set.
func TestNameServerListOtherReaders(t *testing.T) {
	tree := config.NewTree()
	system := tree.GetOrCreateContainer("system")
	withAuto := config.NewTree()
	withAuto.Set("source-address", "auto")
	system.AddListEntry("name-server", "198.51.100.2", config.NewTree())
	system.AddListEntry("name-server", "192.0.2.1", withAuto)
	withIP := config.NewTree()
	withIP.Set("source-address", "192.0.2.10")
	system.AddListEntry("name-server", "203.0.113.3", withIP)

	data := buildDNSFormData(tree)
	assert.Equal(t, []string{"198.51.100.2", "192.0.2.1", "203.0.113.3"}, data.Servers)
	form := buildDNSWorkbenchForm(data)
	require.Len(t, form.Fields, 5)
	assert.Contains(t, form.Fields[4].Description, "/show/system/name-server/<address>/")
}
