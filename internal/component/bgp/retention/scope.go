// Design: docs/guide/graceful-restart.md -- the settings that permit a retention
// Related: ended.go -- the event that ends the retention a removed setting permitted
package retention

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/family"
)

// Setting is a per-family setting of a peer that permits a plugin to retain the
// peer's paths at one stale level. The plugin that retains them registers it, so
// the engine ends the retention with the setting and names no plugin.
type Setting struct {
	// Config is the path, from the peer, of the list that names the families.
	Config []string
	// StaleLevel is the lowest stale level a path has under this setting.
	StaleLevel uint8
}

// Name is how an operator writes the block that holds the families.
func (s Setting) Name() string { return strings.Join(s.Config[:len(s.Config)-1], " ") }

// Scope is the families one setting permits, or no longer permits, for a peer.
type Scope struct {
	Setting    string
	StaleLevel uint8
	Families   []family.Family
}

// settingSet holds the registered settings in the order they arrived. Safe for
// concurrent use.
type settingSet struct {
	mu   sync.Mutex
	list []Setting
}

var registered settingSet

var (
	errSettingPath      = errors.New("a retention setting needs the path of a block and of its family list")
	errSettingLevel     = errors.New("a retention setting needs a stale level above 0, which means fresh")
	errSettingDuplicate = errors.New("a retention setting is registered twice")
)

// MustRegisterSetting registers setting. It is for a plugin's init, and panics on
// a setting that is not valid or is registered already.
func MustRegisterSetting(setting Setting) {
	if err := registered.add(setting); err != nil {
		panic("BUG: retention: " + err.Error())
	}
}

func (s *settingSet) add(setting Setting) error {
	if len(setting.Config) < 2 {
		return errSettingPath
	}
	if setting.StaleLevel == 0 {
		return errSettingLevel
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, known := range s.list {
		if known.Name() == setting.Name() {
			return fmt.Errorf("%w: %s", errSettingDuplicate, setting.Name())
		}
	}
	s.list = append(s.list, setting)
	return nil
}

// ScopesIn answers what each registered setting permits in resolved, the resolved
// configuration of one peer. A setting that names no known family is absent, so
// two configurations that permit the same retention answer equal values.
func ScopesIn(resolved map[string]any) []Scope { return registered.scopesIn(resolved) }

func (s *settingSet) scopesIn(resolved map[string]any) []Scope {
	s.mu.Lock()
	settings := slices.Clone(s.list)
	s.mu.Unlock()
	var scopes []Scope
	for _, setting := range settings {
		var node any = resolved
		for _, word := range setting.Config {
			fields, _ := node.(map[string]any)
			node = fields[word]
		}
		var families []family.Family
		for _, entry := range configvalue.ListEntries(node) {
			if fam, known := family.LookupFamily(entry.Key); known {
				families = append(families, fam)
			}
		}
		if len(families) > 0 {
			scopes = append(scopes, Scope{Setting: setting.Name(), StaleLevel: setting.StaleLevel, Families: families})
		}
	}
	return scopes
}

// Withdrawn answers what current permits and next does not, nil when next permits
// all of it.
func Withdrawn(current, next []Scope) []Scope {
	var withdrawn []Scope
	for _, scope := range current {
		var kept []family.Family
		for _, candidate := range next {
			if candidate.Setting == scope.Setting {
				kept = candidate.Families
			}
		}
		var gone []family.Family
		for _, fam := range scope.Families {
			if !slices.Contains(kept, fam) {
				gone = append(gone, fam)
			}
		}
		if len(gone) > 0 {
			withdrawn = append(withdrawn, Scope{Setting: scope.Setting, StaleLevel: scope.StaleLevel, Families: gone})
		}
	}
	return withdrawn
}
