// Design: docs/research/vpp-deployment-reference.md -- registered startup requirements
// Related: startup_feature.go -- StartupFeature types, validation, and config parsing

package vpp

import "github.com/ze-software/ze/internal/component/plugin/registry"

// RegisterStartupFeature registers a startup requirement from the package
// owning the feature. The VPP component never names its consumers. Call from
// init before the plugin registry is sealed; safe for concurrent registration.
func RegisterStartupFeature(name string, input StartupFeature) error {
	feature, err := startupFeatures.register(name, input, addVPPConfigRead)
	if err != nil {
		return err
	}
	if input.Runtime == nil {
		return nil
	}
	return registerStartupDoctor(name, feature)
}

// addVPPConfigRead records root as a config root the VPP component reads.
func addVPPConfigRead(root string) error {
	return registry.AddConfigRead(componentVPP, root)
}
