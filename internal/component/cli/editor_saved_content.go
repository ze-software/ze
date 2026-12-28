// Design: docs/architecture/config/change-file-structural-ops.md -- what a saved draft holds
// Related: editor_saved_draft.go -- savedDraftToShow, the same content for an open editor
// Related: editor_draft_rebuild.go -- rebuildDraft

package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
)

// ErrDraftNotParsed says that a text is not a saved draft that Ze can read.
var ErrDraftNotParsed = errors.New("the saved draft cannot be read")

// errDraftWithoutBase says that the content of a draft cannot be computed.
var errDraftWithoutBase = errors.New("the committed configuration that the saved changes apply to cannot be read")

// SavedDraftConfiguration answers the configuration that draft, the text of a
// saved draft, stands for over committed. The settings in that text are not all
// of it when operations are saved too: a member that was deleted and inserted
// again has its delete among them and its insert in the record.
//
// What a forced commit took from its owner is left out: it is pending for nobody.
// The operations of a commit that did not finish are in, because they are still
// saved, and a forced commit applies them.
//
// A draft with neither is answered as it is, and one that does not
// parse gives ErrDraftNotParsed. Otherwise the answer opens with one comment for
// each line of the record, so that the settings start at the line they have in
// the draft.
func SavedDraftConfiguration(draft, committed []byte, schema *config.Schema) ([]byte, error) {
	tree, meta, record, err := config.ParseDraft(string(draft), config.NewSetParser(schema))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDraftNotParsed, err)
	}
	if len(record.Held) == 0 && len(record.Overridden) == 0 {
		return draft, nil
	}
	base, _, err := parseEditingConfig(string(committed), schema)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errDraftWithoutBase, err)
	}
	e := &Editor{schema: schema}
	saved := savedDraft{present: true, tree: tree, meta: meta, record: record}
	saved.against.stored = config.DigestText(committed)
	content, err := e.rebuildDraft(draftRebuild{committed: base, saved: e.withoutDone(nil, saved), unfinished: true})
	if err != nil {
		return nil, err
	}
	lines := 0
	for line := range strings.Lines(string(draft)) {
		if !strings.HasPrefix(line, "# ") {
			break
		}
		lines++
	}
	return []byte(strings.Repeat("#\n", lines) + config.SerializeSet(content, schema)), nil
}
