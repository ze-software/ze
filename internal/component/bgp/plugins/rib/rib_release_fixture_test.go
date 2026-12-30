// Design: docs/architecture/plugin/rib-storage-design.md -- release fixture.
package rib

// releaseRoutes runs the operator's release for a fixture that reads one answer.
// A refusal is that answer, so a comparison with the released count fails on it.
func (r *RIBManager) releaseRoutes(selector string) any {
	result, err := r.releaseRetainedRoutes(selector)
	if err != nil {
		return err
	}
	return result
}
