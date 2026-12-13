// Design: docs/architecture/dns/lan-resolver.md -- Request path
// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: register.go -- the service block and its scoped check

package dnsresolver

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// The status counts describe configured members, including a group once
// regardless of its size. Only the immutable policy reaches the query path.
type resolverAccess struct {
	policy     *sourceaccess.Policy
	allowCount int
	denyCount  int
}

func buildResolverAccess(block map[string]any, groups policygroup.Lookup) (resolverAccess, error) {
	allow := sourceaccess.Members(block, "allow-from")
	deny := sourceaccess.Members(block, "deny-from")
	p, err := sourceaccess.Build("service dns-resolver", allow, deny, groups)
	if err != nil {
		return resolverAccess{}, err
	}
	return resolverAccess{policy: p, allowCount: len(allow), denyCount: len(deny)}, nil
}

func (a resolverAccess) requireAddress() error {
	if a.policy.HasAllowedAddress() {
		return nil
	}
	return opererr.New(
		"service dns-resolver is enabled without an address in allow-from",
		"The resolver would refuse every client. To permit queries, add `allow-from <LAN or subscriber prefix>`.",
		"set service dns-resolver allow-from <LAN or subscriber prefix>",
	)
}

// validateResolverAccess checks only the resolver's extra requirement.
// The reference walk owns malformed members and missing definitions. It
// retains the cause when startup leaves out a referenced definition.
func validateResolverAccess(tree *config.Tree) error {
	block := tree.GetContainerPath(resolverBlock)
	if block == nil {
		return nil
	}
	raw, _ := block.Get("enabled")
	enabled, _ := configvalue.Bool(raw)
	if !enabled {
		return nil
	}
	root := tree.GetContainer(configRootPolicy)
	groups := policygroup.FromLookupData(func(kind, name string) (map[string]any, bool) {
		if root == nil {
			return nil, false
		}
		entry := root.GetList(kind)[name]
		if entry == nil {
			return nil, false
		}
		return entry.ToPluginMap(), true
	})
	// Only a resolved policy can violate the resolver's address requirement.
	if access, err := buildResolverAccess(block.ToPluginMap(), groups); err == nil {
		return access.requireAddress()
	}
	return nil
}
