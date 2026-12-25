// Design: docs/architecture/container/image-store.md -- the fetch: how a registry is reached, from the registry list
// Related: registry_config_zetest.go -- the functional-test daemon's variant
// Related: registry_list.go -- the registry list and listedClientConfig
// Related: fetch_steps.go -- defaultClientConfig

//go:build !zetest

package imagestore

import "github.com/ze-software/ze/internal/plugins/container/registry"

// engineClientConfig answers how the store reaches the registry a reference
// names, in a shipped ze: only from the registry list of the running config.
// A registry with no entry or no usable source-address is refused. The list is
// read at each call, so a config change reaches the next fetch.
func engineClientConfig(reference registry.Reference) (registry.Config, error) {
	config, _, err := listedClientConfig(appliedRegistries.current(), reference)
	return config, err
}
