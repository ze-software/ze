> **Pre-Alpha.** This page is auto-generated from `ze help command --json`.

# Command Catalog

## Contents

- [clear](#clear) (1)
- [show](#show) (2)

## Pipe operators

Every piped command lists its accepted operators by availability qualifier (`always`, `with-rows`, `when-streaming`, `local-only`); an operator absent from a command's summary is refused by name.

| Operator | Class | Surface | Argument | Repeated | Description |
|----------|-------|---------|----------|----------|-------------|
| `json` | global | all | `[<option>]` | refuse | JSON output |
| `ndjson` | global | all | none | refuse | One JSON object per line |
| `table` | global | all | none | refuse | Render as table |
| `text` | global | all | none | refuse | Space-aligned columns |
| `yaml` | global | all | none | refuse | YAML output |
| `raw` | global | all | none | refuse | Dispatcher JSON, unformatted |
| `no-more` | global | all | none | idempotent | Disable paging |
| `log` | stream | all | none | idempotent | Append each update instead of replacing it, where the command keeps answering |
| `save` | global | local-only | `<path>` | compose | Write the answer to a file |
| `match` | data | all | `<text>` | compose | Keep the rows holding this text |
| `count` | data | all | none | refuse | Count the rows |
| `first` | data | all | `<n>` | compose | Take first N rows |
| `last` | data | all | `<n>` | compose | Take last N rows |
| `display` | data | all | `<field>...` | compose | Answer with these fields, in this order |
| `fill` | data | all | `[<option>]` | refuse | Bring the remaining columns back, in the command's order or a named one |
| `resolve` | data | all | none | idempotent | Reverse DNS for IP addresses |
| `origin` | data | all | none | idempotent | ASN and network for IP addresses |

## clear

| Command | Mode | Description |
|---------|------|-------------|
| `clear beta` | offline | Clear \| beta |

### `clear beta`

Mode: offline

**Pipes:** not available

This command runs offline.

## show

| Command | Mode | Description |
|---------|------|-------------|
| `show alpha` | daemon | Alpha |
| `show zeta` | read-only | Zeta \| first |

### `show alpha`

Mode: daemon | Wire: `show_alpha`

**Pipes:** not available

### `show zeta`

Zeta details
Zeta second line

Mode: read-only | Wire: `show_zeta`
Answer shape: `tab`
Address fields: `address`

**Requires backend:** `rib`
**Task support:** stream

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `family` | `enum` | yes | `blue`, `red` | The color to show | Rows of the other color are left out. |

**Pipes:** always: `json`, `save`; with-rows: `match`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Named chains:
- `quick` -- short view (`match up | count`)

Command-specific:
- `detail` `<value>` -- show detail

**Subcommands:** `brief`, `detail`

---

*3 commands total.*
