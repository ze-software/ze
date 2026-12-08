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
