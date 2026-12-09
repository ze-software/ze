# Session adoption choices accepted; `ze config edit -f` refuses a stored name

Thomas Mangin, 2026-12-08, answering two questions of the operator
configuration workflow work. His words come through voice transcription; the
answer below is the transcribed text, verbatim:

> accept the four adoption choices, and make -f refuse

## The four adoption choices

The choices are the ones commit `e3bdadf591` ("config: fix shell rollback,
disconnect, adoption, empty commit") built, which he accepted as built:

1. A session editor (SSH, attached console) offers adoption when it opens. It
   lists the other sessions of the same user@origin that hold pending changes,
   secrets masked, and the operator adopts with `adopt <session-id>` or
   `adopt all`. It never blocks on a yes/no prompt: anything else declines,
   the changes stay pending, and they are offered again at the next open.
2. The offer is by identity. It does not check whether the earlier session's
   connection is still open.
3. Adopting requires the `config set` permission.
4. Only sessions of the same user and the same origin are offered or
   adoptable.

Recorded as four rows of `docs/architecture/config/yang-config-design.md`,
"Design decisions", the page the `// Design:` headers of
`internal/component/cli/editor_adopt.go` and `model_commands_adopt.go` link.

## The session verbs renamed (2026-12-09)

On 2026-12-09 Thomas renamed the three session verbs of the config editor.
His words, voice-transcribed, verbatim and in order:

> disconnect is the wrong word, discard ??

> discard session / resume session

> ok verb first. go

> should who be show session ?

> show sessions ?

He then asked whether the names should carry the origin:

> should it be show ssh session / resume ssh session .. / discard ssh session .. ?

He was answered no, because editing sessions come from SSH, web and local
origins, and he ruled:

> ok keep it unqualified, go

| Old verb | New verb | Permission |
|----------|----------|------------|
| `who` | `show sessions` | none: never authorization-checked |
| `disconnect <session-id>` | `discard session <session-id>` | `config discard` |
| `adopt <session-id>` | `resume session <session-id>` | `config set` |
| `adopt all` | `resume session all` | `config set` |

The old words are removed, and no alias keeps them. The names stay
unqualified: none carries `ssh` or another origin. The four adoption choices
above stand unchanged; only the command names they cite changed.

Recorded as a row of `docs/architecture/config/yang-config-design.md`,
"Design decisions", and the command names in the four adoption rows there
were updated to the new verbs.

## `ze config edit -f` of a stored name

The question: `ze config edit -f <file>` edits the file on disk, and when the
folder's store also holds a stored config of that name, every save wrote the
loose file's content into that stored config's rollback history while the
stored config itself stayed as it was. "make -f refuse" decides that `-f`
refuses such a name before the editor opens, and points at
`ze config edit <name>`, which edits the stored config through the daemon.

Recorded as a row of `docs/architecture/config/syntax.md`, "Design
decisions", the page the `// Design:` header of
`internal/component/config/cli/cmd_edit.go` links.
