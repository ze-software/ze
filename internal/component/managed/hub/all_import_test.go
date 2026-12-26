// Design: docs/architecture/fleet-config.md -- link compiled-in plugin registrations and YANG schemas for managed hub unit tests.

package hub_test

import (
	// Trigger all plugin init() registrations (YANG schemas and managed alarm kinds)
	// for hub tests, mirroring internal/component/plugin/server/all_import_test.go.
	_ "github.com/ze-software/ze/internal/component/plugin/all"
)
