# The error inventory

`./le arch error-inventory` lists the places in the code where a message
reaches a user, and says for each one whether it meets
`ai/rules/user-facing-errors.md`: the message names what went wrong, why, and
the exact command that fixes it.

`report` lists every site from the three sources below. `check` and the
commit gate refuse only a plain message a change adds at one of this
package's own writers ("The check and the commit gate").

| Action | What it answers |
|--------|-----------------|
| `report` | Every message site the three sources below find in the tree, one row each, then one count line per surface: `surface=<name> sites=<n> typed=<n> plain-names-command=<n> plain=<n>` |
| `check` | Refuses a change that adds a plain message at a surface writer no other gate judges |

A row carries the surface, the file and line, the owner package, the
subsystem directory, the status and the pre-rank. The status is one of three:

| Status | Meaning |
|--------|---------|
| `typed` | The writer receives the operator error type with a fix |
| `plain-names-command` | A plain message whose literal text names a command: `ze ` or `./le ` at a word start followed by a lowercase word, or a config statement (`set `, `delete `) at the start of the text or right after a quote or backtick. It does not meet the rule, because no tool can prove the command fixes the problem |
| `plain` | Any other message |

The pre-rank orders the worklist: 1 for an operator surface with error
severity or a refusal, 2 for an operator surface with warning severity, 3 for
`./le` tooling. The report sorts its rows by pre-rank, then surface, file and
line, and prints each message Go-quoted, so a newline in it stays on its row.
`| json` answers the same rows through the shared renderer.
<!-- source: internal/le/arch/errorinventory/inventory.go -- Row, Status, PreRank -->
<!-- source: internal/le/arch/errorinventory/actions.go -- actions -->
<!-- source: internal/le/arch/errorinventory/report.go -- treeReport, Text -->

## Where the rows come from

The inventory scans nothing another gate already scans. It reads three site
lists and joins them:

| Source | Read through | Surfaces it gives |
|--------|--------------|-------------------|
| operator-error | `archoperatorerror.Sites` | `daemon-command` for a command or RPC handler's refusal, `config-verify` for a config verifier's |
| doctor-coverage | `archdoctorcoverage.Scan` | `log` for a Warn or Error log line, a report raise or a health row; `doctor` for a `diagnostic.Diagnostic` finding |
| writer | this package's writer table (below) | `local-cli`, `mcp`, `rest`, `web`, `gnmi`, `grpc`, `le` |

Two sources can name one site: a registered handler that returns a gRPC
status error is a handler refusal and a writer call on the same line. The
merge keys every row by file and line and keeps one row per pair, from the
first source in the order of the table above. The writer's row of that line
is dropped, so the site is counted once and judged by the gate that owns it.

Each source's own verdict maps onto the three statuses:

| Source verdict | Status |
|----------------|--------|
| operator-error `typed` | `typed` |
| operator-error `plain` or `pass-through` | judged by the returned expression's text: `plain-names-command` when it names a command, `plain` otherwise. A pass-through hands on an error the site did not build, so nothing proves it carries a fix |
| doctor-coverage finding with its `Fix` set | `typed`: the Diagnostic record is the doctor surface's operator error type, and its `Fix` clears the finding |
| any other doctor-coverage site | judged by its message's text. A log line that names a declared doctor code is covered for doctor's purposes: `ze doctor` reports the problem, but the line itself names no fix the code declares. A `"fix"` log attribute is not in the site list, so it is not read |

A handler refusal ranks as a refusal. A log line or report raise ranks by
the level its call names. A health row and a doctor finding carry no level
in the site list, and both are a problem the operator is shown as one, so
they rank as errors, never below the warnings.

Every row carries its owner package, the directory of its file, and its
enclosing subsystem directory, read by `docindex.SubsystemOf` (rendered as
`subsystem=<dir>` in text and `"subsystem"` in JSON), the same lookup
doctor-coverage uses.

A source that answers fewer sites than the checkout is known to hold is
refused with exit 2, never reported as a cleaner tree: a scan that matched no
registration, logger or writer shape would otherwise answer zero plain
messages. The floors are in `checkoutFloors`, and the action tests replace
them for their fixture trees.
<!-- source: internal/le/arch/errorinventory/inventory.go -- Scan -->
<!-- source: internal/le/arch/errorinventory/merge.go -- mergeRows, operatorErrorStatus, doctorCoverageStatus, doctorCoveragePlace, checkFloor -->
<!-- source: internal/le/arch/errorinventory/actions.go -- checkoutFloors -->

## The surface writers

A surface writer is a call or literal that hands a message to a user on a
surface neither `./le arch operator-error` (registered handler returns and
error answers) nor `./le arch doctor-coverage` (log lines, report raises,
health rows, doctor findings) lists: the local `ze` program's refusals and
stderr writes, MCP error results, REST error bodies, web refusals, gNMI and
gRPC status errors, and `./le` refusals (`leaction.ReportError`, the
`human.Refusal` type) and report findings. A refusal an `./le` action hands
to `Area.Refuse` is not read: the method is called on an imported type the
syntax cannot name. They are
declared once, in the `writers` table of
`internal/le/arch/errorinventory/writers.go`, each with its surface and the
arguments that carry the message. A new writer helper is one row there.

The local CLI writer `command.LocalRefusal` takes a `*opererr.Error`.
The inventory checks its argument so it can also judge earlier revisions
that passed formatted text. The parser uses `command.LocalUsage` to display
help and syntax instructions. Those displays are outside the refusal table.

For writers that accept text or a plain error, a site is `typed` when its
message argument was built from the operator error type with a fix: an
`opererr.New` or `opererr.Wrap` call whose fix is not the empty literal, a
name bound to one, a parameter, variable or field declared `*opererr.Error`, or a
function of the tree that answers only operator errors. Its text reaches the
writer through `.Error()`, a format, a concatenation or a `textbuf` chain.
`.Problem()`, `.Why()` and `.Fix()` each drop the rest of the error, so a
message built from one of them is plain. An operator error held in a
variable of type `error` cannot be seen from the syntax, and reads as plain.
<!-- source: internal/le/arch/errorinventory/writers.go -- writers -->
<!-- source: internal/le/arch/errorinventory/classify.go -- classify, carries, namesCommand -->
<!-- source: internal/le/arch/errorinventory/inventory.go -- preRankOf -->

A multi-result call is judged at the result assigned to the writer's argument.
Each non-nil return for that result must be an operator error with a fix; a
plain alternative keeps it plain. An operator error in a different result
does not type the selected result. Assignment and variable declarations retain
the same result position through nested helper calls.
<!-- source: internal/le/arch/errorinventory/classify.go -- assignmentValue, answersOperatorError, returnsOnlyOperatorErrors -->

The first result of the standard library's `errors.AsType[*opererr.Error]`
has the same explicit target-type proof as a variable declared `*opererr.Error`.
Import aliases are resolved to their package paths. Its boolean result, another
target type and an unrelated function named `AsType` supply no such proof; a
locally bound qualifier cannot stand in for the `errors` import. A directly
supplied `opererr.New` or `opererr.Wrap` still must name a nonempty fix.
<!-- source: internal/le/arch/errorinventory/classify.go -- callResultIsOperatorError -->

A local variable declared `*opererr.Error` keeps that proof when a later plain
assignment fills it. A short declaration that shadows it starts a new binding.
For a receiver method, the receiver must have a declared concrete named type:
the classifier reads that type's method and judges its selected return value
by the same rule as a package function. A dynamic interface call or an
unresolved receiver remains plain.
The scan reads every build-tag variant. If more than one declaration has the
same receiver type and method name, that method remains unproved rather than
selecting one platform's implementation by source order.
The same receiver lookup applies to direct fields. For example, the inventory
counts `outcome.refusal` as typed when the declared type of `outcome` has
one struct declaration and its `refusal` field has type `*opererr.Error`.
The inventory resolves imports in the file that declares the field. A type
with several build variants supplies no proof.
<!-- source: internal/le/arch/errorinventory/classify.go -- localBinding, function, receiverType, operatorErrorField -->

### Adding a writer

The inventory contains errors, refusals and warnings. Fixed positive progress
messages on stderr need no recovery command. The closed `progressMessages`
table names the exact source file, function, writer and single string literal
of each reviewed non-error, with its reason: two OTA boot-stream phase
announcements, and the connect line and the name question of the plugin debug
shell. They are omitted from error rows. Another site, changed text, a
dynamic message or an added operand still receives the ordinary error checks.
`TestDeclaredOTAProgressIsNotAnError` holds these boundaries; adding a table
entry requires source review and a corresponding positive and error control.
<!-- source: internal/le/arch/errorinventory/progress.go -- progressMessages, declaredProgress -->

A new helper that hands a message to a user (an answer function on a new
surface, a refusal type in `./le`) is one row in `writers`, and nothing
else in the package changes. The row says:

| Field | What it holds |
|-------|---------------|
| `surface` | the surface the message reaches; a new surface is a new `Surface` value and its count line |
| `shape` | how the writer is called: a function (`shapeCall`), an unexported method (`shapeMethod`: any call of that method name inside the package at `path`, on any receiver expression, because the syntax cannot name the receiver's type; `receiver` only names the row in the report), a print to `os.Stderr` (`shapeStderrPrint`, `shapeStderrMethod`), a composite literal of a type (`shapeLiteral`), or a composite literal of an `./le` struct type whose name ends in `Finding` that sets a message field (`shapeFinding`). The message fields are the one list `findingMessageFields` beside it: the fields whose text the report prints as the finding (`Message`, `Detail`, `Reason`, `Fix` and the rest), never its place, subject or category. A literal that sets none of them, such as the key `Finding{Path, Package, Name}` or a zero `Finding{}`, is no message site; a positional literal sets every field and counts. Every `string`, `[]string` or `*opererr.Error` field of a finding type is named by exactly one of `findingMessageFields` and `findingIdentityFields`, and `TestEveryFindingTextFieldIsClassified` reads the tree to hold that, so a new text field is red until it is classified. A finding type that declares no message field is worded by its report's renderer instead, and is named with that renderer in `rendererWordedFindings`: today `compoundguard.Finding` (`CheckReport.Text`), `unreadleaves.Finding` and `citation.DanglingFinding` (each package's `Report.Text`), `citation.AnchorFinding` (`AnchorReport.Text`), and `weakened.renamedFinding` (`renamedLines`). Their literals are no message site, and no writer row reads a renderer, so the inventory does not judge those five reports' wording. The same test refuses a finding type that declares no message field and is not in that list |
| `path`, `ident` | the import path and name the call or type resolves to; an unexported helper is matched in its own package |
| `message` | the span of arguments or literal elements that carry the message: from `first` up to but excluding `last`, `last` 0 meaning through the end |
| `within` | optional: limit the row to these directories, placed before a broader row of the same writer |
<!-- source: internal/le/arch/errorinventory/writers.go -- findingMessageFields, findingIdentityFields, rendererWordedFindings, carriesMessage -->
<!-- source: internal/le/arch/errorinventory/scan.go -- literalRows, rowsUnder -->

The row for `./le` action refusals reads `{surface: SurfaceTooling, shape:
shapeCall, path: leactionPath, ident: "ReportError", message: span{0, 1}}`.
Add a case for the new writer to `TestErrorInventoryFindsEachWriter`
(`classify_test.go`) in the same change, so the row is proved to match.

## The check and the commit gate

`./le arch error-inventory check` judges the lines your unpushed commits and
working tree changed, against the same base the other line-scoped `arch`
checks read. `./le commit create` runs the same judgement over the commit it
prepares, because the package registers it into the change-set seam
(`changecheck.Register`, listed in `docs/contributing/committing.md`). The
commit form scans the tree twice, with the carried Go files as the commit
leaves them and as its parent holds them, and refuses a row the commit adds:
a file, writer and message the parent holds fewer of. Moving an old plain
line is not an addition; a new or reworded one is. A commit that carries no
shipped Go file is admitted without a scan.

It refuses a row only when all of these hold:

| Condition | Why |
|-----------|-----|
| The row comes from this package's writer table | A handler refusal is `./le arch operator-error check`'s to judge, and a log line, report raise, health row or doctor finding is `./le arch doctor-coverage check`'s |
| No other source names the same file and line | The merge gives such a line to the gate that owns it, so a registered handler returning a plain gRPC status error is refused by operator-error, never twice |
| Its status is `plain` or `plain-names-command` | Only `typed` meets the rule |
| The change adds it | A site already in the tree is the worklist's, listed by `report`, never refused |

The refusal names each site's file and line, surface, status, writer and
message, then why, then the fix: hand the writer an operator error built
with `opererr.New(problem, why, fix)`, rendered with `.Error()` where the
writer takes a string, or for a `plugin.Response` error answer, built with
`plugin.OperatorErrorResponse`.

The commit form reads the other two gates' sites over the side the commit
leaves (`archoperatorerror.SitesOnSide`, `archdoctorcoverage.ScanSide`), and
only when its own writer scan found a row the commit adds. A commit adding no
plain writer row costs two parses of the tree, the writer scan of each side;
one adding one costs two more, one for each other source, and no source is
scanned twice.
<!-- source: internal/le/arch/errorinventory/report.go -- judgeChange, addedRows, unowned, refused, CheckReport.Text -->
<!-- source: internal/le/arch/errorinventory/inventory.go -- ownedRows -->
<!-- source: internal/le/arch/errorinventory/register.go -- init -->
<!-- source: internal/le/arch/errorinventory/actions.go -- runCheck -->
