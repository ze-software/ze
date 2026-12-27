package yang

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWalkSkipsKeyOfAnotherModuleAndJudgesItsOwn proves ValidateTreeAllModules
// walks each contributing module independently without rejecting another
// module's keys while still validating every key each module owns.
//
// VALIDATES: AC-6 -- a shared section holding valid keys from two modules
// yields zero validation errors, and a bad value under either module's key is
// reported once at that key's path.
// PREVENTS: walkTree refusing keys declared by a sibling module contributing
// to the same top-level section, or failing to report invalid values under
// either module.
func TestWalkSkipsKeyOfAnotherModuleAndJudgesItsOwn(t *testing.T) {
	const alphaModule = `module alpha-conf {
    namespace "urn:ze:test:alpha";
    prefix a;
    container shared {
        leaf port {
            type uint16 {
                range "1..100";
            }
        }
    }
}`
	const betaModule = `module beta-conf {
    namespace "urn:ze:test:beta";
    prefix b;
    container shared {
        leaf weight {
            type uint8 {
                range "1..10";
            }
        }
    }
}`

	resolved, err := resolveModuleTexts(t, alphaModule, betaModule)
	require.NoError(t, err)
	validator := NewValidator(resolved)

	t.Run("valid keys from both modules produce zero errors", func(t *testing.T) {
		data := map[string]any{
			"port":   "80",
			"weight": "5",
		}
		assert.Empty(t, validator.ValidateTreeAllModules("shared", data))
	})

	t.Run("bad value under first module is reported once", func(t *testing.T) {
		data := map[string]any{
			"port":   "999",
			"weight": "5",
		}
		errs := validator.ValidateTreeAllModules("shared", data)
		require.Len(t, errs, 1)
		assert.Equal(t, "shared/port", errs[0].Path)
		assert.Equal(t, ErrTypeRange, errs[0].Type)
	})

	t.Run("bad value under second module is reported once", func(t *testing.T) {
		data := map[string]any{
			"port":   "80",
			"weight": "99",
		}
		errs := validator.ValidateTreeAllModules("shared", data)
		require.Len(t, errs, 1)
		assert.Equal(t, "shared/weight", errs[0].Path)
		assert.Equal(t, ErrTypeRange, errs[0].Type)
	})

	t.Run("bad values under both modules are each reported once", func(t *testing.T) {
		data := map[string]any{
			"port":   "999",
			"weight": "99",
		}
		errs := validator.ValidateTreeAllModules("shared", data)
		require.Len(t, errs, 2)
		assert.Equal(t, "shared/port", errs[0].Path)
		assert.Equal(t, ErrTypeRange, errs[0].Type)
		assert.Equal(t, "shared/weight", errs[1].Path)
		assert.Equal(t, ErrTypeRange, errs[1].Type)
	})
}
