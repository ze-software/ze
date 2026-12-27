package config

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
)

// newTestValidator creates a YANG validator loaded with core + BGP schemas.
func newTestValidator(t *testing.T) *yang.Validator {
	t.Helper()
	schema, err := yang.DefaultLoader()
	require.NoError(t, err)
	return yang.NewValidator(schema)
}
