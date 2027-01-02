# Configuration Tokenizer

**Source:** ExaBGP `configuration/core/format.py`, `configuration/core/parser.py`
**Purpose:** Document configuration file tokenization

---

## Overview

ExaBGP uses a custom tokenizer for configuration files. The format is similar to JUNOS configuration but with some differences.

---

## Token Types

### Delimiters

| Character | Meaning |
|-----------|---------|
| `{` | Section start |
| `}` | Section end |
| `;` | Statement end |
| `,` | List separator |
| `[` | List start |
| `]` | List end |

### Strings

| Character | Meaning |
|-----------|---------|
| `"` | Double-quoted string (preserves spaces) |
| `'` | Single-quoted string (preserves spaces) |
| `#` | Comment to the end of the line. ExaBGP drops it; Ze keeps it as trivia for the parser to attach (see "Comments" below) |

### Whitespace

- Space (` `) and tab (`\t`) separate tokens
- Newlines are significant only for line continuation
- Multiple spaces collapse to single separator

---

## Line Continuation

Lines ending with `\` continue to the next line:

```
peer peer-east { \
    remote { ip 192.168.1.2; as 65002; } \
    router-id 1.1.1.1; \
}
```

---

## Escape Sequences

In quoted strings:

| Sequence | Meaning |
|----------|---------|
| `\b` | Backspace |
| `\f` | Form feed |
| `\n` | Newline |
| `\r` | Carriage return |
| `\t` | Tab |
| `\uXXXX` | Unicode codepoint |
| `\\` | Literal backslash |

---

## Tokenization Algorithm

```python
def tokens(stream):
    spaces = [' ', '\t', '\r', '\n']
    strings = ['"', "'"]
    syntax = [',', '[', ']']
    eol = [';', '{', '}']
    comment = ['#']

    for line in stream:
        line = unescape(line)
        parsed = []
        quoted = ''
        word = ''

        for char in line:
            if char in comment and not quoted:
                if word:
                    parsed.append(word)
                    word = ''
                break  # Ignore rest of line

            elif char in eol and not quoted:
                if word:
                    parsed.append(word)
                    word = ''
                parsed.append(char)
                yield parsed  # End of statement
                parsed = []

            elif char in syntax and not quoted:
                if word:
                    parsed.append(word)
                    word = ''
                parsed.append(char)

            elif char in spaces and not quoted:
                if word:
                    parsed.append(word)
                    word = ''

            elif char in strings:
                if quoted == char:
                    quoted = ''
                    parsed.append(word)
                    word = ''
                elif not quoted:
                    quoted = char

            else:
                word += char

        # Error if unclosed quote or incomplete line
        if word or parsed:
            raise ValueError('incomplete line')
```

---

## Pre-processing

Before tokenization, the `formated()` function normalizes input:

```python
def formated(line):
    # Strip and convert tabs to spaces
    line = line.strip().replace('\t', ' ')

    # Add spaces around brackets/parens
    line = line.replace(']', ' ]').replace('[', '[ ')
    line = line.replace(')', ' )').replace('(', '( ')
    line = line.replace(',', ' , ')

    # Collapse multiple spaces
    while '  ' in line:
        line = line.replace('  ', ' ')

    return line
```

---

## Tokenizer Class

```python
class Tokeniser:
    def __init__(self):
        self.next = deque()      # Lookahead buffer
        self.tokens = []         # Current line tokens
        self.generator = iter([])
        self.consumed = 0        # Tokens consumed

    def replenish(self, content):
        """Set new token list for parsing."""
        self.next.clear()
        self.tokens = content
        self.generator = iter(content)
        self.consumed = 0

    def peek(self):
        """Look at next token without consuming."""
        if self.next:
            return self.next[0]
        try:
            peaked = next(self.generator)
            self.next.append(peaked)
            return peaked
        except StopIteration:
            return ''

    def __call__(self):
        """Get next token, consuming it."""
        if self.next:
            self.consumed += 1
            return self.next.popleft()
        try:
            tok = next(self.generator)
            self.consumed += 1
            return tok
        except StopIteration:
            return ''
```

---

## Parser Class

```python
class Parser:
    def __init__(self, scope, error):
        self.tokeniser = Tokeniser()
        self.line = []
        self.end = ''  # Last token: ';', '{', or '}'

    def set_file(self, filename):
        """Parse from file."""
        with open(filename) as f:
            # Handle line continuation with \
            # Tokenize each line
            pass

    def set_text(self, data):
        """Parse from string."""
        pass

    def __call__(self):
        """Get next line of tokens."""
        self.line = next(self._tokens)
        self.end = self.line[-1]  # ';', '{', or '}'
        self.tokeniser.replenish(self.line[:-1])  # Exclude delimiter
        return self.line
```

---

## Example Tokenization

### Input

```
peer peer-east {
    remote {
        ip 192.168.1.2;
        as 65002;
    }
    router-id 1.1.1.1;
    local-as 65001;
    family {
        ipv4/unicast;
    }
}
```

### Output Tokens

```python
['peer', 'peer-east', '{']
['remote', '{']
['ip', '192.168.1.2', ';']
['as', '65002', ';']
['}']
['router-id', '1.1.1.1', ';']
['local-as', '65001', ';']
['family', '{']
['ipv4/unicast', ';']
['}']
['}']
```

---

## Ze Implementation Notes

<!-- source: internal/component/config/tokenizer.go -- tokenizer, token, comment, scan, readComment, peekTrivia, takeConsumed -->
<!-- source: internal/component/config/parser_comments.go -- commentScope, headCount -->
<!-- source: internal/component/config/tree_comments.go -- blockComments, statementComments -->

### Go Tokenizer

Ze's tokenizer is a single-pass scanner over the whole input, not ExaBGP's
line-based one. It produces word, quoted string, `{`, `}`, `[`, `]`, `(`, `)`
and `;` tokens with their line and column, and the parser reads them with one
token of lookahead (`peek`, `next`).

**Automatic semicolon insertion.** After a value token (a word, a quoted
string, `]` or `)`), a newline, the end of the input or a `}` produces a
synthetic `;`. A comment ends its line, so it ends a statement the same way a
newline does.

### Comments

A `#` comment runs to the end of its line. The tokenizer does not discard it:
it keeps the text after `#` (the CR of a CRLF line ending excluded) as trivia on
the next real token, never on a synthetic `;`. Each comment records its line,
whether it follows a token on that token's line, and whether a blank line comes
before it. Each token records whether a blank line separates it from the
comment or token before it.

The parser attaches each comment to a statement on the parsed `Tree`
(`parser_comments.go`):

| Comment | Belongs to |
|---------|------------|
| On its own line | The next statement in the same block, as a leading comment |
| After a statement on its line, after `{`, after `}` | That statement, that block's opening line, or that block statement, as a trailing comment |
| Before a block's first statement, detached from it by a blank line | The block's head |
| On the first line of the file, starting `# ze-schema: ` | The file's head, blank line or not, so the stamp stays on line 1 |
| After a block's last statement | The block, as closing comments (at the root, the end of the file) |
| Inside a statement (after `[` in a bracket leaf-list) | That statement, as a leading comment |

A leaf statement's comments sit on its parent `Tree` by name, an
`inactive: <leaf-list> <member>` line's by name and member, and a container's or
list entry's on its own `Tree`. A statement written twice keeps the comments of
both, in source order. `Clone`, `MergeContainer` and `RenameListEntry` carry the
comments with the statement; removing a leaf removes its comments. Comments are
not configuration: `ToMap`, the diff and the set printers ignore them.

### Template Placeholders

<!-- source: internal/component/config/tokenizer_placeholder.go -- placeholderOption, TemplateValues, readTemplateWord, readPlaceholder, atEscapedPlaceholder -->
<!-- source: internal/component/config/parser_template.go -- refuseTemplateNode, refuseTemplateSecret, refuseRowPlaceholders, refuseRawPlaceholders, shownValue -->
<!-- source: internal/component/config/template_text.go -- CheckTemplateSource, RenderTemplate, CheckTemplateSources, TemplateRefusal -->

A template is a configuration text with placeholders, which Ze renders for one
device at a time. Ze checks each `ze:config-template` leaf wherever it validates
a configuration ("Where Ze checks a template", below). No shipped configuration
leaf holds a template yet, so nothing in Ze renders one. The display masks and
the commit guard read the leaf with this parser too, to find the secrets in its
text ([secrets inside a template](../ssh/fixit-bcrypt-hash-credential.md)).
<!-- source: internal/component/config/template_mask.go -- MaskTemplateSource, RejectMaskedTemplateSources -->
<!-- source: internal/component/config/register_template_check.go -- refuseTemplateSources -->

| Placeholder | Stands for |
|-------------|------------|
| `{{.DeviceName}}` | The name of the device |
| `{{.Group}}` | The group of the device |
| `{{.Labels.<key>}}` | The value of the device label `<key>` |

There is no other placeholder, no condition and no loop. A placeholder is a
part of the word or the quoted string that holds it, so
`edge-{{.Labels.site}}` is one token. It can stand in the value of a leaf, in a
member of a leaf-list and in the key of a list entry. In a comment it stays as
written.

**A literal `{{`.** Inside quotes, `\{{` is the text `{{` and opens no
placeholder. A healthcheck that needs braces is written this way in a template:

```
command "docker inspect -f '\{{.State.Running}}' web";
```

The device receives `{{.State.Running}}`. The text of a template is itself a
quoted value in the hub's configuration, and a double-quoted string there turns
`\\` into `\`. The hub's configuration therefore holds `\\{{`, and `\"` for each
quote of the template. Outside quotes there is no such spelling.

Only a tokenizer that holds a `placeholderOption` reads placeholders. Every
parse of a configuration has none, and reads each brace outside quotes as a
delimiter.

**A value cannot add a statement.** The value of a placeholder goes into a
token that is already delimited, and the printer quotes it when it needs quotes.
The parser never reads a token that carries a placeholder as the name of a
statement. A value also cannot bring the `inactive:` mark to a member of a
leaf-list or to a list key. Ze protects the configuration and not the language
inside a leaf: a label in a leaf that holds a shell command is shell text, so
whoever may set that label can run commands on the device.

**Check and render.** `CheckTemplateSource` parses the text with each
placeholder left as text behind a NUL byte, and does not judge a value that
holds one. A literal `{{` has no such mark, so its value is judged.
`RenderTemplate` parses the text with the values of one device, judges every
value, and prints the tree with `Serialize`. The same inputs give the same
bytes. A source has 1 byte to 64 KiB, and a rendered configuration has at most
1 MiB (`fleet.HeldConfigMax`). A schema stamp on the first line, which a
template copied from a saved file brings, does not reach the device.

The check alone refuses:

- a text with no statement: an empty one, or one of blanks and comments
- a text whose top-level statements are all deactivated. The device would receive
  them and run nothing. An active block with nothing in it is accepted
- a source over 64 KiB, or one that holds a NUL byte

Both refuse:

- a statement the schema does not hold, or text that is not a configuration
- an unknown placeholder, or a placeholder in the name of a statement
- a `ze:sensitive` leaf that is not in its `$9$` form, a `ze:bcrypt` leaf that
  is not a hash, and a placeholder in either
- a `ze:ephemeral` node, because the printer never writes it
- a `ze:config-template` leaf, which is a template inside a template
- a placeholder in a `flex`, `freeform` or `inline-list` node, or in a one-line
  entry of a `ze:row-codec` list, because Ze keeps those words as one text. The
  block form of a `ze:row-codec` entry takes placeholders
- text the parser would leave out of the tree with a warning

The render also refuses a label the device does not have
(`TemplateRefusal.MissingLabel`), and its fix is the command that sets the label
on the hub. It refuses a configuration over 1 MiB too.

What a refusal names depends on what it is about:

| Refused | Line | Setting, list or block |
|---------|------|------------------------|
| A value, a list key, a statement that no template can hold, or a placeholder among words Ze keeps as one text | yes | yes |
| Text that is not a configuration, such as a missing `;` or a `}` too many | yes | the setting or the block the parser was reading, none at the top level |
| A statement whose name the hub does not know | yes | the block that holds it. The word itself is left out: it can be the end of a secret written without quotes |
| A placeholder in the name of a statement, an unknown placeholder, one with no closing `}}`, a missing label, a value that brings the `inactive:` mark to a list of values, a NUL byte | yes | no |
| A quoted string with no closing quote | in its words only: `TemplateRefusal.Line` answers none | no |
| The whole text: empty, all deactivated, too long, too long once rendered, or with words the parser would leave out | no | no |

With the line, a refusal names the column of the refused word, counted in bytes
from 1 (`TemplateRefusal.Column`). For a value of several words, that is the
first word. It leaves the column out where the parser kept only the line, such
as for a member of a leaf-list. The check of a whole configuration also puts the leaf that
holds the template first, as an operator types it:

```text
bus hub template edge source: column 10 of line 3 of the template: ...
```

The refusals of an ordinary configuration name the line alone, as before.

No refusal prints a value, a list key or an unknown word of the template,
because a template that is not accepted can hold a clear secret at any place.
`TemplateRefusal` does not expose the parser's `LineError`: its line is a line of
the template, not of the configuration file that holds the template.
<!-- source: internal/component/config/line_error.go -- LineError, textPlace, refusedColumn -->
<!-- test: internal/component/config/template_check_test.go TestTemplateRefusalNamesTheColumn -->

**Where Ze checks a template.** `CheckTemplateSources` is registered as the
located validator `config-template`, so it runs with the other checks of a whole
configuration. It leaves a deactivated template out, and its code is
`config-template-invalid` (`ze show diagnostic config-template-invalid`).

| Entry point | A template that Ze refuses |
|-------------|----------------------------|
| A reload, `ze config validate`, a commit in any editor (`force` included), a web upload, a commit over REST, gRPC or gNMI | The whole configuration is refused |
| `ze start` | The block that holds the template is left out and reported, and the rest of the configuration starts. A feature that registers that block as a closed one (`RegisterClosedBlock`) keeps it in the running configuration, reported with what the feature does not do |
| `set` in an editor or a form of the web interface | Kept in the draft. The commit judges it |
| `ze config set`, `deactivate`, `activate`, `fmt -w` and `migrate -o` on a file | Written. These commands judge the statement or the syntax, and not the whole configuration |
| An offline import, `ze data restore`, `ze config rollback`, and `rollback` in an editor over a file | Written as it is |

A text from the last two rows is judged by the next load or by
`ze config validate`.
<!-- source: internal/component/config/register_template_check.go -- CodeConfigTemplateInvalid -->
<!-- source: internal/component/config/validate_sections.go -- ValidateCustomSections -->
<!-- test: internal/component/config/template_check_test.go TestTemplateCheckAtEachLoad -->
<!-- test: internal/component/cli/template_check_test.go TestTemplateCheckEntryPoints -->
<!-- test: internal/component/config/cli/cmd_validate_template_test.go TestValidateNamesTheRefusedTemplate -->
<!-- test: cmd/ze/hub/config_validation_template_test.go TestConfigValidationHookRefusesATemplate -->

---

**Last Updated:** 2026-12-28
