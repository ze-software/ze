// Design: docs/architecture/api/process-protocol.md -- a batch that mixes network instances is applied one instance at a time

package networkinstance

// Group is the items of one network instance, in the order the batch held them.
type Group[T any] struct {
	// Instance is the name the key function of GroupByInstance gave.
	Instance string
	Items    []T
}

// GroupByInstance splits items by the instance that key gives for each one. The
// groups stand in the order their instances first appear. An empty batch has no
// group. A batch of one instance, the usual one, is one group that borrows items
// and copies none. The groups of a mixed batch hold copies.
//
// GroupByInstance compares the names as they are: key MUST give one spelling for
// the default instance.
func GroupByInstance[T any](items []T, key func(*T) string) []Group[T] {
	if len(items) == 0 {
		return nil
	}
	first := key(&items[0])
	mixed := false
	for i := 1; i < len(items); i++ {
		if key(&items[i]) != first {
			mixed = true
			break
		}
	}
	if !mixed {
		return []Group[T]{{Instance: first, Items: items}}
	}
	var groups []Group[T]
	position := make(map[string]int)
	for i := range items {
		instance := key(&items[i])
		at, seen := position[instance]
		if !seen {
			at = len(groups)
			position[instance] = at
			groups = append(groups, Group[T]{Instance: instance})
		}
		groups[at].Items = append(groups[at].Items, items[i])
	}
	return groups
}
