// Design: docs/architecture/container/image-store.md -- known container registry suggestions for completion
// Related: register.go -- container plugin registration
// Related: registry/reference.go -- HubName single declaration

package container

import (
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/plugins/container/registry"
)

const (
	knownContainerRegistriesValidatorName = "known-container-registries"
	knownDockerHubComment                 = "Docker Hub. Short image names use it"
)

func init() {
	configyang.RegisterSuggestion(
		knownContainerRegistriesValidatorName,
		knownContainerRegistryValues,
		describeKnownContainerRegistry,
	)
}

func knownContainerRegistryValues() []string {
	return []string{registry.HubName}
}

func describeKnownContainerRegistry(value string) string {
	if value == registry.HubName {
		return knownDockerHubComment
	}
	// refuse-by-default: guards configyang.RegisterSuggestion -- unknown values return empty so the completer falls back to its generic label.
	return ""
}
