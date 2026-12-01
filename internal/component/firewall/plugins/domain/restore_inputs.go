// Design: docs/architecture/firewall/firewall-domain-group.md -- selecting saved answers for restored rules.
// Related: cache.go -- saved-answer validation shared with startup and refresh.

package domain

import (
	"context"
	"fmt"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func selectRestoreAnswers(ctx context.Context, sections []rpc.ConfigSection, source *storage.RestoreInputCapture) error {
	return visitRestoreAnswers(ctx, parseDomainConfig(sections), func(unit nameKey) error {
		return captureRestoreAnswer(source, unit)
	})
}

func visitRestoreAnswers(ctx context.Context, cfg *domainConfig, visit func(nameKey) error) error {
	for _, groupName := range cfg.referencedGroups() {
		g, found := cfg.groupByName(groupName)
		if !found {
			return fmt.Errorf("domain group %s does not define any DNS names", groupName)
		}
		if len(g.Names) == 0 {
			return fmt.Errorf("domain group %s does not define any DNS names", groupName)
		}
		for _, name := range g.Names {
			for _, fam := range families {
				if err := ctx.Err(); err != nil {
					return err
				}
				unit := nameKey{group: groupName, name: name, family: fam}
				if err := visit(unit); err != nil {
					return fmt.Errorf("domain group %s, name %s, family %s: %w", groupName, name, fam.label, err)
				}
			}
		}
	}
	return nil
}

func captureRestoreAnswer(source *storage.RestoreInputCapture, unit nameKey) error {
	key := storedAnswerKey(unit)
	value, err := source.ReadKey(key)
	if err != nil {
		return err
	}
	if _, err := decodeSavedAnswer(value, unit.family); err != nil {
		return err
	}
	return source.Keep(key, value)
}
