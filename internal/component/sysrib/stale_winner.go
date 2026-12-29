// Design: docs/architecture/rib/unified-locrib.md -- a stale winner the kernel already forwards on
// Related: sysrib.go -- recomputeForwarding and cascadeRecompute, which decline a retained winner
// Related: fibimport.go -- the permission sweep and the next-hop tracking, which decline it too

package sysrib

// retainedByKernel reports whether route is a route of the previous run of Ze
// that the kernel still forwards on, so Ze has nothing to program for it: the
// source marked it stale, Ze has no install outstanding for the prefix, and Ze
// removed no install of the prefix in this run. A better route that Ze
// programmed took the retained one's place in the kernel, so when a stale path
// wins the prefix back it is programmed as any other.
//
// The caller MUST hold s.mu.
func (s *sysRIB) retainedByKernel(key prefixKey, route *protocolRoute) bool {
	if !route.stale {
		return false
	}
	if s.programmedByZe(key) {
		return false
	}
	_, removed := s.removedInRun[key]
	return !removed
}

// recordInstall records that Ze holds entry in the FIB for the prefix. The
// caller MUST hold s.mu for writing.
func (s *sysRIB) recordInstall(key prefixKey, entry *outgoingChange, verdict fibVerdict) {
	s.installed[key] = installedEntry(entry, verdict)
	delete(s.removedInRun, key)
}

// forgetInstall records that Ze takes its entry for the prefix out of the FIB
// while the prefix keeps a best route. It changes nothing where Ze has no
// install outstanding. The caller MUST hold s.mu for writing.
func (s *sysRIB) forgetInstall(key prefixKey) {
	if !s.programmedByZe(key) {
		return
	}
	delete(s.installed, key)
	s.removedInRun[key] = struct{}{}
}
