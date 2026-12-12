// Design: docs/architecture/testing/ci-format.md -- compiled plugin observers.
// Related: plugin_fixture_07_irr.go -- the IRR re-admission observers read their events here.
// Related: plugin_fixture_filter_wire_transports.go -- the filter-wire observer reads its source's events here.

package fixture

import "fmt"

// updateRoutes is one received UPDATE event as an observer that judges import
// verdicts reads it. An ingress denial reaches an attached process as the
// withdrawal of every route the denied UPDATE names (reactor
// enqueueFilteredIngress, RFC 4271 Section 9), so a prefix the import chain
// rejected arrives as a del entry: only an add entry is a route the import
// chain accepted.
type updateRoutes struct {
	text      string   // the update object, quoted in a failure
	announced []string // prefixes of add entries
	withdrawn []string // prefixes of del entries, a denial's withdrawal included
	defect    error    // the event could not be read as an UPDATE
}

// readUpdateRoutes sorts the NLRI entries of one parsed update object by their
// action. An entry whose action is neither add nor del is a defect of the
// event, never skipped: the observer could not tell what the import chain did
// with it.
func readUpdateRoutes(update map[string]any) updateRoutes {
	judged := updateRoutes{text: text07(update)}
	families, _ := update["nlri"].(map[string]any)
	for family, raw := range families {
		for _, rawEntry := range array07(raw) {
			entry := object07(rawEntry)
			action, _ := entry["action"].(string)
			var prefixes []string
			for _, element := range array07(entry["nlri"]) {
				prefix, isText := element.(string)
				if !isText {
					prefix, _ = object07(element)["prefix"].(string)
				}
				prefixes = append(prefixes, prefix)
			}
			switch action {
			case eventActionAdd:
				judged.announced = append(judged.announced, prefixes...)
			case eventActionDel:
				judged.withdrawn = append(judged.withdrawn, prefixes...)
			default:
				judged.defect = fmt.Errorf("%s entry with action %q, neither add nor del: update=%s", family, action, judged.text)
				return judged
			}
		}
	}
	return judged
}
