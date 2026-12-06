// Design: docs/architecture/config/transaction-protocol.md -- native preparation shares reload acceptance.
// Related: config_prepare.go -- ConfigPreparation contract and reload execution.

package server

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/callsite"
)

// RegisterConfigPreparation declares native preparation from its owner's
// register.go init. Safe for concurrent use; invalid, duplicate and sealed
// declarations preserve the registry. Names follow the YANG identifier shape.
func RegisterConfigPreparation(name string, prepare ConfigPrepare) error {
	owner := callsite.Package(2)
	return registry.WithRegistration("config preparation", name, func() error {
		if !validEngineMethodName(name) {
			return fmt.Errorf("config preparation %q has an invalid name", name)
		}
		if prepare == nil {
			return fmt.Errorf("config preparation %q has no handler", name)
		}
		configPreparationMu.Lock()
		defer configPreparationMu.Unlock()
		for _, registered := range configPreparations {
			if registered.name == name {
				return fmt.Errorf("config preparation %q is already registered by %s", name, registered.owner)
			}
		}
		configPreparations = append(configPreparations, configPreparationRegistration{name, owner, prepare})
		return nil
	})
}
