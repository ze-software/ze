// Design: docs/architecture/bgp/README.md -- Policy Filter Chain and Lazy Route View
// Related: policy.go -- the chain whose members name a plugin's filter

package filterapi

import "sync"

// filterNameForms holds what MustRegisterFilterNameForm was told, by plugin
// name. It is bounded by the compiled-in plugins.
//
//nolint:gochecknoglobals // Registry filled from init(), as the attribute handlers are.
var filterNameForms struct {
	mu       sync.RWMutex
	byPlugin map[string]string
}

// MustRegisterFilterNameForm says in plain words which names the filter name
// patterns a plugin declares take, such as "an AS-SET name, such as AS-TEST". A
// refusal of a chain reference shows it in place of the expression, which an
// operator cannot be asked to read. A plugin calls it once, from its init(). An
// empty argument or a second call for one plugin is a defect in Ze.
func MustRegisterFilterNameForm(plugin, form string) {
	if plugin == "" {
		panic("BUG: filterapi: a filter name form registered for no plugin")
	}
	if form == "" {
		panic("BUG: filterapi: plugin " + plugin + " registered an empty filter name form")
	}
	filterNameForms.mu.Lock()
	defer filterNameForms.mu.Unlock()
	if _, registered := filterNameForms.byPlugin[plugin]; registered {
		panic("BUG: filterapi: plugin " + plugin + " registered its filter name form twice")
	}
	if filterNameForms.byPlugin == nil {
		filterNameForms.byPlugin = make(map[string]string)
	}
	filterNameForms.byPlugin[plugin] = form
}

// FilterNameForm answers the form plugin registered, and false when it
// registered none: the caller then shows the pattern itself. Safe for
// concurrent use.
func FilterNameForm(plugin string) (string, bool) {
	filterNameForms.mu.RLock()
	defer filterNameForms.mu.RUnlock()
	form, registered := filterNameForms.byPlugin[plugin]
	return form, registered
}
