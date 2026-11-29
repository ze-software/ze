// Design: docs/functional-tests.md -- test-only internal plugins
// Related: register.go -- registers the two modules with the schema

// Package yang provides the YANG schemas of the optionalboot test plugins.
package yang

import _ "embed"

// ZeFakeOptionalOwnerConfYANG is the section the owner plugin owns.
//
//go:embed ze-fake-optional-owner-conf.yang
var ZeFakeOptionalOwnerConfYANG string

// ZeFakeOptionalProviderConfYANG is the section the provider plugin owns.
//
//go:embed ze-fake-optional-provider-conf.yang
var ZeFakeOptionalProviderConfYANG string
