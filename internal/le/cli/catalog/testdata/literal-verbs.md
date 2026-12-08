> **Pre-Alpha.** This page is auto-generated from `ze help command --json`.

# Command Catalog

## Contents

- [\`show\`](#show) (1)
- [contents](#contents-1) (1)
- [show!](#show-1) (1)
- [show?](#show-2) (1)
- [表示](#表示) (1)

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

## \`show\`

| Command | Mode | Description |
|---------|------|-------------|
| `` `show` route `` | read-only | Backtick |

### `` `show` route ``

Mode: read-only

**Pipes:** not available

## contents

| Command | Mode | Description |
|---------|------|-------------|
| `contents route` | read-only | Reserved |

### `contents route`

Mode: read-only

**Pipes:** not available

## show!

| Command | Mode | Description |
|---------|------|-------------|
| `show! route` | read-only | Punctuation |

### `show! route`

Mode: read-only

**Pipes:** not available

## show?

| Command | Mode | Description |
|---------|------|-------------|
| `show? route` | read-only | Collision |

### `show? route`

Mode: read-only

**Pipes:** not available

## 表示

| Command | Mode | Description |
|---------|------|-------------|
| `表示 route` | read-only | Unicode |

### `表示 route`

Mode: read-only

**Pipes:** not available

---

*5 commands total.*
