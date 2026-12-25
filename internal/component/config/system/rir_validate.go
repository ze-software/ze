// Design: docs/architecture/resolve.md -- system rir delegation-source URL and source-address validation
// Related: register.go -- registers this validator and closed leaves at init
// Related: internal/component/resolve/irr/known_rir_sources.go -- single declaration of suggested RIR URLs

package system

import (
	"github.com/ze-software/ze/internal/component/config"
	resolveirr "github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// validateRIRDelegationSourceURL enforces the one-condition pairing on each
// system/rir/delegation-source entry: source-address without url is refused
// with the suggested url fix (or delete source-address when file is set).
// url without source-address is refused by config.RegisterSourceAddress.
func validateRIRDelegationSourceURL(entry *config.Tree, registry string) error {
	if entry == nil {
		return nil
	}
	rawURL, _ := entry.Get("url")
	rawFile, _ := entry.Get("file")
	rawSource, _ := entry.Get("source-address")
	if rawURL != "" {
		return nil
	}
	if rawSource == "" {
		return nil
	}
	if rawFile != "" {
		var what, fix textbuf.Buffer
		what.Str("system rir delegation-source ").Str(registry).Str(": source-address cannot be set with file")
		fix.Str("delete system rir delegation-source ").Str(registry).Str(" source-address")
		return opererr.New(
			what.String(),
			"Local RIR file imports open no network connection and take no source-address",
			fix.String(),
		)
	}
	suggestedURL := resolveirr.SuggestedRIRDelegationURL(registry)
	var what, fix textbuf.Buffer
	what.Str("system rir delegation-source ").Str(registry).Str(": url is not set")
	if suggestedURL == "" {
		fix.Str("set system rir delegation-source ").Str(registry).Str(" url <url>")
	} else {
		fix.Str("set system rir delegation-source ").Str(registry).Str(" url ").Str(suggestedURL)
	}
	return opererr.New(
		what.String(),
		"Ze contacts no registry that the configuration does not name",
		fix.String(),
	)
}
