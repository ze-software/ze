// Design: docs/architecture/web-interface.md -- explicit native saved sessions in artifacts.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	editor "github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/artifact"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

// artifactFileClear answers the command that removes from an artifact the draft
// or the change file at path, which an editor names beside its configuration.
// What an editor names by default acts on the store of the daemon, which is
// another configuration.
func artifactFileClear(id, path string) string {
	var line textbuf.Buffer
	line.Str("ze request config artifact key delete artifact ")
	command.WriteInvocationValue(&line, id)
	line.Str(" key ")
	command.WriteInvocationValue(&line, zefs.KeyFileActive.Key(filepath.Base(path)))
	return line.String()
}

// artifactLineCorrection says how to replace the configuration name in an
// artifact with a corrected copy.
func artifactLineCorrection(id, name string) string {
	var steps textbuf.Buffer
	steps.Str("correct or delete each line in a copy of the configuration, upload the copy with `ze request config artifact upload begin`, `append` and `finish`, and run `ze request config artifact import artifact ")
	command.WriteInvocationValue(&steps, id)
	steps.Str(" name ")
	command.WriteInvocationValue(&steps, name)
	return steps.Str(" transfer <token>` with the token of the upload").String()
}

// artifactSessionCommands answers the commands that act on the session of name
// in an artifact, and the one that checks the artifact. Those of the
// configuration editor are no commands here. The discard takes no path, so
// nothing drops one change alone.
func artifactSessionCommands(id, name string) editor.SessionCommands {
	line := func(action, flag string) string {
		var line textbuf.Buffer
		line.Str("ze request config artifact session ").Str(action).Str(" artifact ")
		command.WriteInvocationValue(&line, id)
		line.Str(" name ")
		command.WriteInvocationValue(&line, name)
		return line.Str(flag).String()
	}
	var check textbuf.Buffer
	check.Str("ze show config artifact check artifact ")
	command.WriteInvocationValue(&check, id)
	return editor.SessionCommands{
		CommitForce: line("commit", " force"),
		DiscardAll:  line("discard", ""),
		Save:        line("save", ""),
		Check:       check.String(),
	}
}

// artifactSessionConflicts is the refusal of a commit over conflicts, with the
// commands of the session that answer it.
func artifactSessionConflicts(conflicts []editor.Conflict, commands editor.SessionCommands) error {
	why := strings.TrimRight(editor.ConflictsText("No committed configuration changed.\n", conflicts), "\n")
	return opererr.New("The artifact session has conflicting changes.", why, commands.ConflictAnswers(conflicts))
}

// artifactChangeFileRefusal is the refusal of an operation of user over a change
// file of theirs that cannot be read. It leaves out the error of the editor, which
// names commands that are none here.
func artifactChangeFileRefusal(name, user string, commands editor.SessionCommands) error {
	var problem textbuf.Buffer
	problem.Str("your pending changes in ").Str(zefs.KeyFileActive.Key(filepath.Base(editor.ChangePath(name, user)))).Str(" cannot be read")
	return opererr.New(problem.String(),
		"nothing was done. Discarding them drops every change that is not saved, in any login of yours, and what you saved in artifact sessions. "+
			"What your other logins saved stays",
		commands.DiscardAll)
}

// artifactRemoval is one file that has to go before a discard can go on.
type artifactRemoval struct {
	what, command string
}

// artifactDiscardRefusal says what the discard of user would take from others,
// and gives the commands that clear the way. The question itself names a
// `discard force`, which is no command here, and says that the others are told,
// which nothing here does. So only its first line and its losses are used.
//
// Each command removes one file that holds what somebody would lose. The draft
// goes last, because it holds the saved settings of every user.
func artifactDiscardRefusal(id, name, user string, question *contract.DiscardQuestion) error {
	var why textbuf.Buffer
	var removals []artifactRemoval
	inDraft, ownFile := false, false
	for i := range question.Lost {
		loss := &question.Lost[i]
		owner, file := loss.User, "the change file of "+loss.User+", with every change of theirs that is not saved"
		own := loss.User == user
		if own {
			owner, file = "another login of yours", "your change file, with every change that is not saved, in any login of yours"
		}
		if loss.Changes != "" {
			why.Str("these changes of ").Str(owner).Str(" would be lost with it:\n")
			for line := range strings.Lines(loss.Changes) {
				why.Str("    ").Str(strings.TrimSuffix(line, "\n")).Byte('\n')
			}
		}
		if loss.Unreadable {
			why.Str("the change file of ").Str(loss.User).Str(" cannot be read, so what is in it cannot be listed\n")
		}
		if loss.InDraft {
			inDraft = true
		}
		if loss.InChangeFile || loss.Unreadable {
			ownFile = ownFile || own
			removals = append(removals, artifactRemoval{what: file, command: artifactFileClear(id, editor.ChangePath(name, loss.User))})
		}
	}
	if inDraft {
		draft := "the saved draft, with every setting saved in it, yours and those of others"
		if len(removals) != 0 {
			draft += ", and the saved deletes, renames and copies of each user whose change file goes too"
		}
		if !ownFile {
			draft += ". Your saved deletes, renames and copies stay in your change file until the discard drops them"
		}
		removals = append(removals, artifactRemoval{what: draft, command: artifactFileClear(id, editor.DraftPath(name))})
	}
	if len(removals) == 0 {
		// The editor names a file for every loss, so only a defect gets here.
		return opererr.New(question.Problem, "Ze cannot tell which file of the artifact holds those changes",
			artifactSessionCommands(id, name).Check)
	}
	last := removals[len(removals)-1]
	why.Str("this command cannot ask you. To discard your changes anyway, run ")
	if len(removals) == 1 {
		why.Str("the command below, and then the same discard again. Nobody is told what it removes\nthe command removes ")
	} else {
		why.Str("each command below in this order, and then the same discard again. Nobody is told what they remove\n")
		for _, removal := range removals[:len(removals)-1] {
			why.Str("to remove ").Str(removal.what).Str(", first run: ").Str(removal.command).Byte('\n')
		}
		why.Str("the last command removes ")
	}
	return opererr.New(question.Problem, why.Str(last.what).String(), last.command)
}

// artifactSessionOperation reopens native account/local-origin records for
// every explicit operation. Storage owns those records; no Editor survives a
// callback and committed reads never implicitly enter this session path.
func artifactSessionOperation(action string) artifactOperation {
	return func(ctx context.Context, owner *artifact.Owner, user string, args command.ValidatedArgs) (plugin.ResponseData, error) {
		if err := editor.ValidateUser(user); err != nil {
			return nil, err
		}
		var text []byte
		if token, found := args.Keyed("text"); found {
			var err error
			text, err = owner.Text(ctx, user, token)
			if err != nil {
				return nil, err
			}
		}
		result := plugin.Map{"committed": false}
		err := owner.ChangeStore(ctx, user, artifactValue(args, "artifact"), func(target storage.Storage) (err error) {
			name, err := storage.StoredConfigName(target, artifactValue(args, "name"))
			if err != nil {
				return err
			}
			if err := boundedArtifactSession(target, name); err != nil {
				return err
			}
			ed, err := editor.NewIsolatedEditorWithStorage(target, name)
			if err != nil {
				return err
			}
			defer func() { err = errors.Join(err, ed.Close()) }()
			ed.SetDraftClearCommand(artifactFileClear(artifactValue(args, "artifact"), editor.DraftPath(name)))
			commands := artifactSessionCommands(artifactValue(args, "artifact"), name)
			ed.SetSessionCommands(commands)
			ed.SetLineCorrection(artifactLineCorrection(artifactValue(args, "artifact"), name))
			ed.SetSession(editor.NewEditSession(user, "local"))
			var warnings []string
			ed.SetReplacedReport(func(text string) { warnings = append(warnings, text) })
			// Before the resume: a candidate in an artifact is no running commit.
			ed.SetOfflinePromotion()
			damaged := false
			if err := ed.ResumeSession(); err != nil {
				if !editor.IsCorruptChangeFile(err) {
					return err
				}
				if action != "discard" {
					return artifactChangeFileRefusal(name, user, commands)
				}
				damaged = true
			}
			if len(warnings) != 0 {
				result["warnings"] = warnings
			}
			ed.SetPreCommitValidate(func(candidate string) error {
				if len(candidate) > artifact.TextBytesMax {
					return errors.New("the candidate exceeds the 4 MiB artifact text limit")
				}
				return ValidateContentWithContext(candidate, name, config.DetachedValidationContext())
			})
			// enumeration: exempt (these are the action words of request config artifact session, not the verbs a command starts with)
			switch action {
			case "resume", configVerbDiff, "changes", configVerbHistory:
			case formSet, configVerbActivate, configVerbDeactivate:
				mutation := detachedSet
				if action == configVerbActivate {
					mutation = detachedActivate
				}
				if action == configVerbDeactivate {
					mutation = detachedDeactivate
				}
				tokens, err := detachedStatement(text, mutation)
				if err != nil {
					return err
				}
				if err := applyDetachedMutation(ed, tokens, mutation); err != nil {
					return err
				}
			case "replace", "merge":
				loaded, err := ed.ParseLoad(string(text), nil)
				if err != nil {
					return err
				}
				if action == "replace" {
					err = ed.LoadReplace(nil, loaded)
				} else {
					err = ed.LoadMerge(nil, loaded)
				}
				if err != nil {
					return err
				}
			case "delete":
				tokens, err := detachedEditingStatement(text, "delete", "ze request config artifact session delete help")
				if err != nil {
					return err
				}
				if err := ed.DeleteByPath(tokens); err != nil {
					return err
				}
			case "save":
				if err := ed.SaveDraft(); err != nil {
					return err
				}
				if notice := strings.TrimSpace(ed.SaveNotice()); notice != "" {
					warnings = append(warnings, notice)
					result["warnings"] = warnings
				}
			case "discard":
				discard := func() error {
					warning, err := ed.DiscardPending(contract.DiscardRequest{})
					if question, asks := errors.AsType[*contract.DiscardQuestion](err); asks {
						return artifactDiscardRefusal(artifactValue(args, "artifact"), name, user, question)
					}
					if err != nil {
						return err
					}
					if warning != "" {
						warnings = append(warnings, warning)
						result["warnings"] = warnings
					}
					return nil
				}
				if err := discard(); err != nil {
					return err
				}
				if damaged {
					// Each operation is a session of its own. Without a resume the first
					// discard cleared the damaged file, and left what earlier ones saved.
					if err := ed.ResumeSession(); err != nil {
						return err
					}
					if err := discard(); err != nil {
						return err
					}
				}
			case "commit":
				validator, err := editor.NewConfigValidator()
				if err != nil {
					return err
				}
				candidate, err := ed.CommitCandidate(args.Flag("force"))
				if err != nil {
					if conflicts := editor.RefusedConflicts(err); len(conflicts) > 0 {
						return artifactSessionConflicts(conflicts, commands)
					}
					return err
				}
				validation := validator.ValidateTransition(ed.OriginalContent(), candidate)
				if refusing := validation.Refusing(); len(refusing) > 0 {
					return fmt.Errorf("the artifact candidate is invalid: %s", refusing[0].Message)
				}
				if len(validation.Warnings) > 0 && !args.Flag("force") {
					return opererr.New("The artifact candidate has validation advisories.", validation.Warnings[0].Message,
						"ze request config artifact session commit help")
				}
				var committed *editor.CommitResult
				var content string
				if args.Flag("force") {
					committed, content, err = ed.CommitSessionCandidateForce(time.Now())
				} else {
					committed, content, err = ed.CommitSessionCandidate(time.Now())
				}
				if err != nil {
					return err
				}
				if len(committed.Conflicts) > 0 {
					return artifactSessionConflicts(committed.Conflicts, commands)
				}
				if committed.Applied > 0 {
					if err := ed.NotifyReload(); err != nil {
						warning, err := ed.SettleFailedCommit(err)
						if err != nil {
							return err
						}
						committed.Warnings = append(committed.Warnings, warning)
					}
					if err := ed.MarkCommittedContent(content); err != nil {
						committed.Warnings = append(committed.Warnings, err.Error())
					}
					result["committed"] = true
				}
				warnings = append(warnings, committed.Warnings...)
				for _, issue := range validation.Warnings {
					warnings = append(warnings, issue.Message)
				}
				result["warnings"], result["applied"] = warnings, committed.Applied
			default:
				panic("BUG: unregistered artifact session operation")
			}
			if action == "resume" || action == configVerbDiff {
				result[configVerbDiff] = ed.Diff()
			}
			if action == "changes" {
				changes := ed.PendingChanges(ed.SessionID())
				rows := make([]map[string]any, 0, len(changes))
				for _, change := range changes {
					rows = append(rows, map[string]any{"path": change.Path, "kind": string(change.Kind), "detail": ed.PendingChangeSummary(change)})
				}
				result["changes"] = rows
			}
			if action == configVerbHistory {
				rows, err := configHistoryRows(target, name)
				if err != nil {
					return err
				}
				result["revisions"] = rows
			}
			result["operation"] = action
			encoded, err := json.Marshal(result)
			if err != nil {
				return err
			}
			if len(encoded) > command.BlobRemoteOctetsMax {
				return opererr.New("The complete artifact session answer exceeds the 8 MiB response limit.",
					"The staged operation was not published; no truncated answer or partial artifact was accepted.",
					"ze request config artifact download begin help")
			}
			return nil
		})
		return result, err
	}
}

// boundedArtifactSession bounds every native text record before its parser
// opens the saved state, including other accounts' change files in the draft.
func boundedArtifactSession(source storage.Storage, name string) error {
	prefix := zefs.KeyFileActive.Prefix()
	keys, err := source.ListKeys(prefix)
	if err != nil {
		return err
	}
	for _, key := range keys {
		file := strings.TrimPrefix(key, prefix)
		if file != name && file != editor.DraftPath(name) && !strings.HasPrefix(file, name+storage.EditorChangeSeparator) {
			continue
		}
		content, err := source.ReadKey(key)
		if err != nil {
			return err
		}
		if len(content) > artifact.TextBytesMax {
			return fmt.Errorf("saved artifact text %s exceeds the 4 MiB text limit", file)
		}
	}
	return nil
}
