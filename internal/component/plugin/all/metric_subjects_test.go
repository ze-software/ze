// Design: docs/plugin-development/metrics.md -- every subject that the daemon links
// Related: all.go -- links every compiled-in plugin, and with them their subjects

package all

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/metrics"
)

// VALIDATES: spec-metrics-one-form-1-interfaces phase 3: each subject that the daemon links
// belongs to a plugin of the registry, the state "unreadable" is in each of them, and every
// name of the scrape starts with the target. The interface plugin owns each of its own.
//
// PREVENTS: a subject whose owner is no plugin, or is another one. The process manager finds
// the subjects of a plugin that died by that name, so such a subject looks healthy for ever.
//
// MUTATION: give bondSubject another Owner. With the name of no plugin, the two lists of
// names differ by ze_interface_members. With the name of another plugin, the list of the
// interface plugin lacks interface/bond.
func TestEverySubjectHasTheForm(t *testing.T) {
	const ifacePlugin = "interface"

	var ownedNames, ofInterface []string
	for _, plugin := range registry.Names() {
		for _, subject := range metrics.SubjectsOwnedBy(plugin) {
			form := subject.Form()
			which := form.Target + "/" + form.About
			assertSubjectForm(t, which, &form)

			ownedNames = append(ownedNames, form.StateName)
			for i := range form.Numbers {
				ownedNames = append(ownedNames, form.Numbers[i].Name)
			}
			if plugin == ifacePlugin {
				ofInterface = append(ofInterface, which)
			}
		}
	}
	slices.Sort(ownedNames)
	ownedNames = slices.Compact(ownedNames)

	prometheus := metrics.NewPrometheusRegistry()
	prometheus.RegisterSubjects()
	shown, err := prometheus.Names()
	require.NoError(t, err)
	shown = slices.DeleteFunc(shown, func(name string) bool { return !strings.HasPrefix(name, "ze_") })
	assert.Equal(t, shown, ownedNames, "a name of the scrape belongs to a subject whose owner is no plugin")

	// Two subjects share ze_interface_state, so the names alone do not find each wrong owner.
	// A later phase of the spec adds its subjects here.
	slices.Sort(ofInterface)
	assert.Equal(t, []string{
		"daemon/interfaces",
		"daemon/link-resync",
		"interface/bond",
		"interface/link",
		"interface/traffic",
		"network_instance/interfaces",
	}, ofInterface, "the subjects that the interface plugin owns")
}

func assertSubjectForm(t *testing.T, which string, form *metrics.SubjectForm) {
	t.Helper()
	assert.NotEmpty(t, form.About, "%s: a subject has an about", which)
	assert.Contains(t, form.States, "unreadable", "%s: a plugin that died has no state to show", which)
	assert.Equal(t, "ze_"+form.Target+"_state", form.StateName, "%s", which)
	if form.Target == "daemon" {
		assert.Empty(t, form.Labels, "%s: there is one Ze, so no label names it", which)
	} else if assert.NotEmpty(t, form.Labels, "%s: nothing names its objects", which) {
		assert.Equal(t, form.Target, form.Labels[0], "%s: the first label is the target", which)
	}
	for i := range form.Numbers {
		number := &form.Numbers[i]
		assert.True(t, strings.HasPrefix(number.Name, "ze_"+form.Target+"_"), "%s: %s does not start with its target", which, number.Name)
		assert.Equal(t, number.Counter, strings.HasSuffix(number.Name, "_total"), "%s: %s: a counter ends in _total, and nothing else does", which, number.Name)
	}
}
