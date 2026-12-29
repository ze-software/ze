// Design: docs/architecture/api/process-protocol.md -- the network instance of an event the daemon emits
// Related: typed.go -- Event[T], whose payload can state its instance

package events

// InstancePayload is implemented by the payload of an event about routes or
// peers of one network instance, so the engine can keep the event from an
// endpoint pinned to another one without knowing the type.
type InstancePayload interface {
	// EventNetworkInstance names the instance of the event, "" for the default.
	// confined false means that the payload mixes several instances, or cannot
	// name the one it is about: it then belongs to no pinned endpoint. It MUST
	// answer for a nil receiver.
	EventNetworkInstance() (instance string, confined bool)
}

// PayloadNetworkInstance is the network instance payload states. A payload that
// states none is an event of the default instance.
func PayloadNetworkInstance(payload any) (instance string, confined bool) {
	if scoped, ok := payload.(InstancePayload); ok {
		return scoped.EventNetworkInstance()
	}
	return "", true
}
