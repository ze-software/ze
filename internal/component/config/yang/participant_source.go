// Design: docs/architecture/config/yang-config-design.md -- source display for linked modules.
// Related: compiled_participants.go -- the virtual declarations rendered here.

package yang

import (
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ModuleSource returns the main source of a linked module. The synthetic
// participant module renders its source when requested.
func (s *Resolved) ModuleSource(name string) (model.Source, bool) {
	module, found := s.Module(name)
	if !found {
		return model.Source{}, false
	}
	for _, source := range module.Sources {
		if source.Name != name {
			continue
		}
		if name == busParticipantsModuleName && source.Text == "" {
			source.Text = renderParticipantSource(module)
		}
		return source, true
	}
	return model.Source{}, false
}

func renderParticipantSource(module *model.Module) string {
	prefixes := make(map[string]string, len(module.Imports))
	var out textbuf.Buffer
	out.Str("module ").Str(busParticipantsModuleName).Str(" {\n")
	out.Str("    namespace ").Quoted(busParticipantsNamespace).Str(";\n")
	out.Str("    prefix ").Str(busParticipantsPrefix).Str(";\n\n")
	for _, imported := range module.Imports {
		prefixes[imported.Module] = imported.Prefix
		out.Str("    import ").Str(imported.Module).Str(" { prefix ").Str(imported.Prefix).Str("; }\n")
	}
	out.Str("\n    description \"Synthesized bus block augmentations for registered participant schema nodes.\";\n\n")
	out.Str("    revision ").Str(busParticipantsRevision).Str(" {\n")
	out.Str("        description \"Synthesized from registered participant nodes.\";\n")
	out.Str("    }\n")
	for i := range module.Grafts {
		graft := &module.Grafts[i]
		out.Str("\n    augment \"")
		for _, step := range graft.Target {
			out.Byte('/').Str(prefixes[step.Module]).Byte(':').Str(step.Local)
		}
		out.Str("\" {\n")
		out.Str("        container bus {\n")
		out.Str("            presence ").Quoted(busParticipantPresence).Str(";\n")
		out.Str("            description ").Quoted(busParticipantDescription).Str(";\n")
		out.Str("            ze:help ").Quoted(busParticipantHelp).Str(";\n")
		out.Str("            uses plug:participant-bus;\n")
		out.Str("        }\n")
		out.Str("    }\n")
	}
	return out.Str("}\n").String()
}
