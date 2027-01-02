// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VRRP backend seam tests
// Related: backend.go -- backendHost.applyGroups

package vrrp

// apply answers only whether the backend took the set, for a test that asks nothing
// about one group.
func (h *backendHost) apply(backend string, specs []GroupSpec) error {
	return h.applyGroups(backend, specs).err
}
