# `show fleet sample series`

Show metric history time series for managed devices\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fleet sample series`
- Registry path: `show fleet sample series`
- Mode: Read\-only
- Wire method: `ze-managed:show-fleet-sample-series`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: device\, figure\, unit\, resolution\, start\, end\, value\, sum\, max\, ratio\, count\, observed\-minutes\, total\-minutes\, coverage\, gap\, contributors\, missing\, whole\-period\, part\-period\, labels
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit <declared|device|figure|from|label|label-absent|until|version> <value>`: Narrow series observations by declared\, device\, figure\, from\, label\, label\-absent\, until\, or version; `points <value>`: Ceiling on output points \(1 to 2112\)\: set periods widen to whole UTC sampling slots using the longest interval in range across the 1\-day seam\, and single\-device native slots group by equal time windows across the seam; `reduce`: Fold matching devices per figure across whole UTC sampling slots\: sums and ratios weight contributors by k\/K when missing more than one of K active slots\, max is omitted if any active minute lacks a contributor\, whole\-period\/part\-period count contributors against all S period slots \(including empty ones\)\, and partial or missing devices mean totals can read low
- Pipe aliases: none

Show dual\-resolution metric history series across authorized managed devices over a half\-open UTC time range\, preserving offline gaps\, bucket coverage\, weighted set sums\, whole\-period\/part\-period counts\, and exact aligned peaks\. Narrow or fold observations with \| limit declared\/device\/figure\/from\/label\/label\-absent\/until\/version\, \| reduce\, and \| points \<N\>\. On \| reduce\, periods are widened to whole UTC sampling slots \(using the longest interval in range across the 1\-day seam\) and points is a ceiling\; sums and ratios forgive one missed slot of K active slots and weight fewer by k\/K\, max is omitted whenever any active minute lacks a contributor\, and whole\-period counts devices present in at least S\-1 of S slots including empty ones\. What stays inexact\: partial or missing devices can lower totals\, one forgiven slot can raise a total\, and jitter near slot edges can leave two missed slots\. Known limits L\-1\.\.L\-6\: L\-1 a device whose config fetch fails after interval shrink keeps sending at its old rate and reads low with partial marks until updated\; L\-2 turning sampling off after hourly samples can cut the first\/last period inside an hourly slot\; L\-3 single\-slot periods cannot forgive a missed slot\; L\-4 long\-offline\, silent\, or newly added declared devices keep the partial mark active\; L\-5 a range spanning a lowered hourly interval uses hourly slots and can mask outages under three hours\; L\-6 samples from before upgrading lack saved earlier intervals and can read low with partial marks until they expire\.

## Arguments

No command-specific arguments listed.

## Mapping intents

No vendor equivalent has been curated yet for this Ze command.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
