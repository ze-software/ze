// Design: docs/architecture/bgp/README.md -- Policy Filter Chain and Lazy Route View
// Related: policy.go -- the chain whose members name a plugin's filter

package filterapi

import "sync"

// filterNameForms holds what plugins registered about their filter names, by
// plugin name. It is bounded by the compiled-in plugins.
//
//nolint:gochecknoglobals // Registry filled from init(), as the attribute handlers are.
var filterNameForms struct {
	mu         sync.RWMutex
	byPlugin   map[string]string
	noVariable map[string]struct{}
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

// MustRegisterFilterNamesTakeNoVariable says that no filter name of plugin may
// hold a config variable, such as $remote_as. Config load then refuses such a
// reference itself, at the peer group that holds it. Without it, the reference
// loads when a declared filter could fit, and is judged again for each peer. A
// plugin calls it once, from its init(). An empty argument or a second call for
// one plugin is a defect in Ze.
func MustRegisterFilterNamesTakeNoVariable(plugin string) {
	if plugin == "" {
		panic("BUG: filterapi: filter names that take no variable registered for no plugin")
	}
	filterNameForms.mu.Lock()
	defer filterNameForms.mu.Unlock()
	if _, registered := filterNameForms.noVariable[plugin]; registered {
		panic("BUG: filterapi: plugin " + plugin + " registered twice that its filter names take no variable")
	}
	if filterNameForms.noVariable == nil {
		filterNameForms.noVariable = make(map[string]struct{})
	}
	filterNameForms.noVariable[plugin] = struct{}{}
}

// FilterNamesTakeNoVariable reports whether plugin registered that none of its
// filter names may hold a config variable. Safe for concurrent use.
func FilterNamesTakeNoVariable(plugin string) bool {
	filterNameForms.mu.RLock()
	defer filterNameForms.mu.RUnlock()
	_, registered := filterNameForms.noVariable[plugin]
	return registered
}
