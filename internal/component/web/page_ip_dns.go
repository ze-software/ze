// Design: docs/architecture/web-workbench-pages.md -- IP DNS form page
// Related: workbench_form.go -- Reusable form component
// Related: page_ip_routes.go -- IP Routes page (sibling)

package web

import (
	"html/template"

	"github.com/ze-software/ze/internal/component/config"
)

// dNSFormData holds the DNS resolver configuration for the form. A setting the
// configuration does not hold is empty, never its default: the form submits
// every field, so a save of any other field would configure the default.
type dNSFormData struct {
	Servers        []string
	ResolvConfPath string
	Timeout        string
	CacheSize      string
	CacheTTL       string
}

// buildDNSFormData reads DNS resolver configuration from the config tree.
// Every field is empty when the tree has no DNS section.
func buildDNSFormData(tree *config.Tree) dNSFormData {
	var data dNSFormData
	if tree == nil {
		return data
	}
	if systemTree := tree.GetContainer("system"); systemTree != nil {
		for _, entry := range systemTree.GetListOrdered("name-server") {
			if addr := systemTree.ListEntryKey("name-server", entry.Key); addr != "" {
				data.Servers = append(data.Servers, addr)
			}
		}
		if dnsTree := systemTree.GetContainer("dns"); dnsTree != nil {
			if resolvConfPath, ok := dnsTree.Get("resolv-conf-path"); ok {
				data.ResolvConfPath = resolvConfPath
			}
			if timeout, ok := dnsTree.Get("timeout"); ok {
				data.Timeout = timeout
			}
			if cacheSize, ok := dnsTree.Get("cache-size"); ok {
				data.CacheSize = cacheSize
			}
			if cacheTTL, ok := dnsTree.Get("cache-ttl"); ok {
				data.CacheTTL = cacheTTL
			}
		}
	}

	return data
}

// buildDNSWorkbenchForm constructs a WorkbenchFormData for DNS configuration.
func buildDNSWorkbenchForm(data dNSFormData) WorkbenchFormData {
	fields := []WorkbenchFormField{
		{
			Name:        "resolv-conf-path",
			Path:        "system/dns/resolv-conf-path",
			Label:       "resolv.conf Path",
			Type:        wbFormTextType,
			Value:       data.ResolvConfPath,
			Description: "Path where Ze writes resolver configuration",
		},
		{
			Name:        wbFormTimeoutField,
			Path:        "system/dns/timeout",
			Label:       "Query Timeout",
			Type:        wbFormNumberType,
			Value:       data.Timeout,
			Description: "DNS query timeout in seconds",
		},
		{
			Name:        "cache-size",
			Path:        "system/dns/cache-size",
			Label:       "Cache Size",
			Type:        wbFormNumberType,
			Value:       data.CacheSize,
			Description: "Maximum number of cached DNS entries (0 disables cache)",
		},
		{
			Name:        "cache-ttl",
			Path:        "system/dns/cache-ttl",
			Label:       "Cache TTL",
			Type:        wbFormNumberType,
			Value:       data.CacheTTL,
			Description: "Maximum cache TTL in seconds",
		},
		{
			Name:        wbFormServersField,
			Label:       "Static Name Servers",
			Type:        wbFormListType,
			Items:       data.Servers,
			Description: "Static DNS name servers (set each entry's source-address under /show/system/name-server/<address>/)",
		},
	}

	return WorkbenchFormData{
		Title:      "DNS Configuration",
		Fields:     fields,
		SaveURL:    "/config/form/",
		DiscardURL: "/show/ip/dns/",
	}
}

// handleDNSPage renders the DNS configuration form content for the workbench.
func handleDNSPage(renderer *Renderer, tree *config.Tree) template.HTML {
	data := buildDNSFormData(tree)
	formData := buildDNSWorkbenchForm(data)
	return renderer.renderComponent("workbench_form", workbenchForm(formData))
}
