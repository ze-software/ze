# Scope records

One file per RFC, `<stem>.md`, holding Thomas's decision on whether an RFC that
Ze's own code follows is in scope. A commit whose shipped Go starts to cite an
RFC with no summary waits for this decision, and so does a commit that adds the
summary of such an RFC.

| Rule | Reason |
|------|--------|
| Only `./le rfc scope`, run from Thomas's own terminal, writes a record | The decision is his. The action also writes a receipt that `./le commit create` compares with the record, so a record written or edited by hand is refused |
| A record holds five fields: `RFC`, `Profile`, `Use`, `Decision` and `Date` | `Profile` is a file name of `standards/rfc/profiles/` without its `.md`, or `none`. `Use` says what Ze's code does under the RFC, and `Decision` is his words |
| A record is no summary | It holds no requirement, enrolls nothing and enters no figure. It never says that Ze owes the RFC nothing |
| `none` keeps the RFC out of scope, and a profile puts it in | With a profile, the RFC also needs its finished summary in that profile |
| A record must agree with the tree | `none` beside an enrolled summary is refused, and so is a profile the summary does not name |
| A record is replaced, never edited | When Thomas changes his mind he runs the line again |

`./le rfc check` judges the form of every record here and whether the tree
contradicts it. The states a record settles are in
`docs/contributing/rfc-conformance-gates.md` ("Whether an RFC is accounted for",
"The scope record").
