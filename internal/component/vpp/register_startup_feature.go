// Design: docs/research/vpp-deployment-reference.md -- registered startup requirements
// Related: startup_feature.go -- StartupFeature types, validation, and config parsing

package vpp

import "github.com/ze-software/ze/internal/component/plugin/registry"

// RegisterStartupFeature registers a startup requirement from the package
// owning the feature. The VPP component never names its consumers. Call from
// init before the plugin registry is sealed; safe for concurrent registration.
func RegisterStartupFeature(name string, input StartupFeature) error {
	feature, err := startupFeatures.register(name, input)
	if err != nil {
		return err
	}
	for _, root := range feature.reads {
		if err := registry.AddConfigRead(componentVPP, root); err != nil {
			startupFeatures.withdraw(name)
			return err
		}
	}
	if input.Runtime == nil {
		return nil
	}
	return registerStartupDoctor(name, feature)
}
