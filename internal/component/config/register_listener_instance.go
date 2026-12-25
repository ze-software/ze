// Design: docs/architecture/config/syntax.md -- the network instance a listener entry names
// Related: listener_instance_refusal.go -- refuseListenerInstances, registered here

package config

// A listener entry names its network instance on every service, because all the
// lists share one YANG grouping. This check refuses it on a service that cannot
// open a socket there.
func init() {
	if err := RegisterLocatedTreeValidator("listener-network-instance", refuseListenerInstances); err != nil {
		panic("BUG: config: listener network instance validator: " + err.Error())
	}
}
