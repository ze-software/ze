// Design: docs/architecture/resolve.md -- system peeringdb URL and source-address validation
// Related: register.go -- registers this validator and closed leaves at init
// Related: internal/component/resolve/irr/consumers.go -- IRR consumers declaring PeeringDB needs

package system

import (
	"net/url"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	resolveirr "github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/component/resolve/peeringdb"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	peeringDBFixURL      = "set system peeringdb url " + peeringdb.KnownURL
	peeringDBFixSource   = "set system peeringdb source-address auto"
	peeringDBSchemeHTTP  = "http"
	peeringDBSchemeHTTPS = "https"
)

// validatePeeringDBURLTree refuses a configuration where a consumer needs
// PeeringDB AS-SET discovery (a bare AS number with no explicit AS-SET) and
// system peeringdb url/source-address are absent, or where source-address is
// written without url, or where url is not a valid HTTP(S) URL.
func validatePeeringDBURLTree(tree *config.Tree) error {
	if tree == nil {
		return nil
	}
	var rawURL, rawSource string
	if pdb := tree.GetContainerPath("system/peeringdb"); pdb != nil {
		rawURL, _ = pdb.Get("url")
		rawSource, _ = pdb.Get("source-address")
	}
	if rawURL != "" {
		return validatePeeringDBURLValue(rawURL)
	}
	var consumer string
	needed := false
	for _, need := range resolveirr.NeededBy(tree) {
		if need.PeeringDB {
			consumer = need.Where
			needed = true
			break
		}
	}
	if rawSource != "" {
		var what textbuf.Buffer
		what.Str("system peeringdb: url is not set")
		if needed {
			what.Str(", and ").Str(consumer)
		}
		return opererr.New(
			what.String(),
			"Ze contacts no PeeringDB server that the configuration does not name",
			peeringDBFixURL,
		)
	}
	if needed {
		var what, fix textbuf.Buffer
		what.Str("system peeringdb: url and source-address are not set, and ").Str(consumer)
		fix.Str(peeringDBFixURL).Str("\n     ").Str(peeringDBFixSource)
		return opererr.New(
			what.String(),
			"Ze contacts no PeeringDB server that the configuration does not name",
			fix.String(),
		)
	}
	return nil
}

func validatePeeringDBURLValue(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return opererr.Wrap(err,
			"system peeringdb: url "+rawURL+" is not a valid URL",
			"Ze sends PeeringDB API requests to an http or https URL",
			peeringDBFixURL,
		)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != peeringDBSchemeHTTP && scheme != peeringDBSchemeHTTPS {
		return opererr.New(
			"system peeringdb: url "+rawURL+" must use http or https",
			"Ze sends PeeringDB API requests over HTTP or HTTPS",
			peeringDBFixURL,
		)
	}
	if parsed.Host == "" {
		return opererr.New(
			"system peeringdb: url "+rawURL+" has no host",
			"Ze sends PeeringDB API requests to a server host",
			peeringDBFixURL,
		)
	}
	return nil
}
