// Design: docs/contributing/rfc-conformance-gates.md -- discrimination routes for interop carriers
// Related: carriers.go -- interopTrees and interopSuiteOf read the suite metadata registered here
//
// Every interop lab's static carrier facts (package, scenario root, selector
// variable and action) live in internal/le/interoplab/suites as
// interoplab.SuiteMeta. This package links only that lightweight metadata
// package, never lab runners or Ze product packages (such as plugin/all).
// TestEveryInteropLabRegistersItsCatalogHere compares the registered metadata
// to every lab package that holds a register_catalog.go, and
// TestRFCAndCoreDevToolsDoNotLinkPluginAll guards the dependency boundary.

package rfc

import (
	_ "github.com/ze-software/ze/internal/le/interoplab/suites"
)
