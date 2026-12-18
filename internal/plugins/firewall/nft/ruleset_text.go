// Design: docs/architecture/firewall/backend-command-dispatch.md -- the text drawing of one firewall table
// Related: cmd_show.go -- buildRulesetTable, which builds the answer this draws

package firewallnft

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// errRulesetTextNoTable refuses an answer that names no table: drawing it would
// print a ruleset nobody can attribute.
var errRulesetTextNoTable = errors.New("the firewall ruleset answer names no table")

// rulesetText is the one-table answer of `show firewall ruleset | limit name`.
// Chains, terms, sets and elements stay maps, so a field the backend or an
// enricher adds to a row is drawn without an edit here.
type rulesetText struct {
	Table  string           `json:"table"`
	Family string           `json:"family"`
	Chains []map[string]any `json:"chains"`
	Sets   []map[string]any `json:"sets"`
}

// drawRulesetText is the registered text drawing of one firewall table. Terms
// and set elements sit below the depth the generic text table stops at, where
// it prints their count, and the names and counters of the terms are what an
// operator asks this command for. `| json`, `| yaml` and `| table` keep the
// structured answer.
func drawRulesetText(answer json.RawMessage) (string, error) {
	decoder := json.NewDecoder(bytes.NewReader(answer))
	// A counter is drawn digit for digit, never through a float.
	decoder.UseNumber()
	var ruleset rulesetText
	if err := decoder.Decode(&ruleset); err != nil {
		return "", err
	}
	if ruleset.Table == "" {
		return "", errRulesetTextNoTable
	}

	var tb textbuf.Buffer
	tb.Str("table ").Str(ruleset.Table).Str(" family ").Str(ruleset.Family).Byte('\n')
	for _, chain := range ruleset.Chains {
		if err := drawRulesetSection(&tb, "chain", chain, keyTerms, keyName); err != nil {
			return "", err
		}
	}
	for _, set := range ruleset.Sets {
		if err := drawRulesetSection(&tb, "set", set, keyElements, keyValue); err != nil {
			return "", err
		}
	}
	return tb.String(), nil
}

// drawRulesetSection draws one chain or set: a heading line with its name and
// its own fields, then one indented line per nested row, led by the row's lead
// field in an aligned column.
func drawRulesetSection(tb *textbuf.Buffer, kind string, section map[string]any, nested, lead string) error {
	name, err := rulesetFieldText(section[keyName])
	if err != nil {
		return err
	}
	tb.Byte('\n').Str(kind).Byte(' ').Str(name)
	if err := drawRulesetFields(tb, section, keyName, nested); err != nil {
		return err
	}
	tb.Byte('\n')

	var rows []map[string]any
	if raw, present := section[nested]; present && raw != nil {
		list, ok := raw.([]any)
		if !ok {
			return fmt.Errorf("%s %s: %s is not a list", kind, name, nested)
		}
		rows = make([]map[string]any, 0, len(list))
		for _, entry := range list {
			row, ok := entry.(map[string]any)
			if !ok {
				return fmt.Errorf("%s %s: an entry of %s is not an object", kind, name, nested)
			}
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		tb.Str("  no ").Str(nested).Byte('\n')
		return nil
	}

	leads := make([]string, len(rows))
	width := 0
	for i, row := range rows {
		if leads[i], err = rulesetFieldText(row[lead]); err != nil {
			return err
		}
		width = max(width, utf8.RuneCountInString(leads[i]))
	}
	for i, row := range rows {
		tb.Str("  ").PadRight(leads[i], width)
		if err := drawRulesetFields(tb, row, lead, ""); err != nil {
			return err
		}
		tb.Byte('\n')
	}
	return nil
}

// drawRulesetFields appends every field of row as `key value`, in key order,
// except the two its caller draws itself.
func drawRulesetFields(tb *textbuf.Buffer, row map[string]any, lead, nested string) error {
	for _, key := range slices.Sorted(maps.Keys(row)) {
		if key == lead {
			continue
		}
		if key == nested {
			continue
		}
		value, err := rulesetFieldText(row[key])
		if err != nil {
			return err
		}
		tb.Str("  ").Str(key).Byte(' ').Str(value)
	}
	return nil
}

// rulesetFieldText renders one field: text as it stands, an absent, null or
// empty field as `-`, and everything else in its JSON form.
func rulesetFieldText(value any) (string, error) {
	const absent = "-"
	if value == nil {
		return absent, nil
	}
	if text, ok := value.(string); ok {
		if text == "" {
			return absent, nil
		}
		return text, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}
