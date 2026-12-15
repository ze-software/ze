// Design: docs/guide/rpki.md -- candidate PKI isolation and partial-root reloads
package rpki

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/policygroup"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// parseRPKISections resolves candidate credentials and policy address groups
// without modifying the live PKI store. A runtime delivery replaces only the
// roots it contains; an explicit empty section removes that root, whereas
// omission retains its committed value. Policy is decoded before BGP regardless
// of section order, and a policy-only reload re-parses retained BGP config so
// blackhole @group agreements reflect the updated definitions. Startup and the
// stateless verifier pass nil for the previous configuration.
func parseRPKISections(sections []sdk.ConfigSection, previous *rpkiConfig) (*rpkiConfig, error) {
	var store *pki.PKIConfig
	var policySection map[string]any
	var bgpData string
	hasBGP := false
	hasPolicy := false
	if previous != nil {
		store = previous.pkiConfig
		policySection = previous.policySection
		bgpData = previous.rawBGPData
	}
	for _, section := range sections {
		var err error
		switch section.Root {
		case configRootBGP:
			bgpData = section.Data
			hasBGP = true
		case configRootPKI:
			store, err = pki.ParseJSON(section.Data)
		case policy.RootName:
			policySection, err = decodeRPKIPolicySection(section.Data)
			hasPolicy = true
		}
		if err != nil {
			return nil, err
		}
	}

	groups := policygroup.FromSection(policySection)
	var cfg *rpkiConfig
	if hasBGP || (hasPolicy && bgpData != "") {
		var err error
		cfg, err = parseRPKIConfigWithGroups(bgpData, groups)
		if err != nil {
			return nil, err
		}
		cfg.rawBGPData = bgpData
		cfg.policySection = policySection
	} else {
		cfg = &rpkiConfig{
			OriginNotFoundAction: ASPAPolicyAccept,
			ASPAUnknownAction:    ASPAPolicyAccept,
		}
		if previous != nil {
			*cfg = *previous
			// startSessions sorts this slice; the rollback generation must
			// remain independent of the candidate being applied.
			cfg.CacheServers = slices.Clone(previous.CacheServers)
		}
		cfg.policySection = policySection
	}
	if store == nil {
		store = &pki.PKIConfig{}
	}
	if err := pki.Validate(store); err != nil {
		return nil, fmt.Errorf("rpki: candidate PKI: %w", err)
	}
	for _, server := range cfg.CacheServers {
		if server.TLS == nil {
			continue
		}
		if _, err := buildRTRTLSConfig(server.TLS, store); err != nil {
			return nil, fmt.Errorf("rpki: cache %q: %w", server.Address, err)
		}
	}
	cfg.pkiConfig = store
	return cfg, nil
}

// decodeRPKIPolicySection decodes one delivered policy config section into its
// policy subtree map. An empty delivery ("{}") yields an empty non-nil map so
// policygroup.FromSection marks the section delivered with zero groups.
func decodeRPKIPolicySection(data string) (map[string]any, error) {
	if strings.TrimSpace(data) == "" {
		return map[string]any{}, nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return nil, fmt.Errorf("rpki: invalid policy config JSON: %w", err)
	}
	sec := configvalue.Section(policy.RootName, root)
	if sec == nil {
		return map[string]any{}, nil
	}
	return sec, nil
}

func validateRPKISections(sections []sdk.ConfigSection) error {
	_, err := parseRPKISections(sections, nil)
	return err
}
