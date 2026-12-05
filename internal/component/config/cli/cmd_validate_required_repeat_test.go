// Design: docs/architecture/config/syntax.md — entries written under one key
// Related: cmd_validate.go -- the generic ze:required warning

package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/test/yangtest"
)

// requiredRepeatProbe declares a keyless list with a display key, which admits
// two active entries written under one key, and a required address.
const requiredRepeatProbe = `module ze-required-repeat-probe-conf {
  yang-version 1.1;
  namespace "urn:ze:required-repeat-probe";
  prefix probe;
  import ze-extensions { prefix ze; }
  container repeat-probe {
    list block {
      ze:required "address";
      leaf label { type string; ze:display-key; }
      leaf address { type string; }
    }
  }
}`

// TestValidateRequiredNamesARepeatByItsWrittenKey validates, through `ze
// config validate`, two blocks written with no name, the second lacking its
// required address. The tree stores the second block under a generated key,
// and the active configuration keeps it there: a keyless list admits two
// active entries under one key.
//
// VALIDATES: the warning names the block by the key it was written under, and
// its set hint addresses it by its storage key.
// PREVENTS: a warning naming `default#1`, a key no operator wrote, because
// the required check read a lowering (Tree.ToMap) that drops the record of
// the written key.
func TestValidateRequiredNamesARepeatByItsWrittenKey(t *testing.T) {
	t.Cleanup(yangtest.UseModule(t, "ze-required-repeat-probe-conf.yang", requiredRepeatProbe))
	config := "repeat-probe {\n\tblock {\n\t\taddress 192.0.2.1\n\t}\n\tblock {\n\t}\n}\n"

	result := runValidation(config, "ze.conf")

	var warnings []string
	for i := range result.Diagnostics {
		if result.Diagnostics[i].Code == "config-required-missing" {
			warnings = append(warnings, result.Diagnostics[i].Message)
		}
	}
	require.Len(t, warnings, 1, "the second block lacks its address: %v", result.Diagnostics)
	assert.True(t, strings.HasPrefix(warnings[0], `repeat-probe/block default: missing required field "address"`), warnings[0])
	_, hint, found := strings.Cut(warnings[0], "(set repeat-probe block ")
	require.True(t, found, "the warning carries its set hint: %s", warnings[0])
	assert.Contains(t, hint, "default#1", "the hint reaches the second block by its storage key")
}
