# CLI text and table layout for mixed records and single-item lists

Thomas Mangin, 2026-12-06.

While reviewing `show bgp` output, Thomas noted that single-value data looked easier to read in row form and fit the screen better than wide horizontal columns, without changing the underlying data format (voice-transcribed):

> I noticed when I looked at the output of ShowBGP that some data was presented in columned form When a row form would have been fitting the screen better and easier to read with no difference of output I believe for data because it could only be one out one data per key and not a list could you investigate that and see if I'm all right

Two layout changes were illustrated in the shared `| text` and `| table` renderer (`internal/component/command/pipe_table.go`), keeping `| json`, `| yaml`, `| ndjson`, and `| raw` byte-for-byte unchanged:

1. A record that holds scalar keys alongside a nested list (such as `show bgp`, `show bgp | summary`, `show bgp health`, and `show bgp rpki`) renders its scalar key-value block on top and places the nested list full-width below it under a `<key>:` heading, instead of indenting the list inside the right-hand value column of the outer record.
2. A list that holds a single object (for example, selecting one peer from `peers`, or a single-peer query) renders vertically as key-value rows instead of as a wide horizontal columnar table.

Thomas also asked whether peer `statistics` and `capabilities` views belong on the pipe side rather than as subcommands (voice-transcribed, duplicating `capabilities` for `statistics` and `capabilities`):

> if we ever have statistics or capabilities they should be | capabilities and | capabilities - do you agree ?

He then confirmed the single-item vertical conversion and the illustrated layout:

> yes selecting a single peer from peers should convert the rendering from horizontal to veritical but what you illustrated looked right

Accordingly:

- Mixed scalar-plus-list records render scalars above and lists full-width below in `| text` and `| table`.
- A single-object list renders vertically as key-value rows in `| text` and `| table`, while multi-object lists stay columnar.
- Structured formats (`| json`, `| yaml`, `| ndjson`, `| raw`) keep their existing data shape unchanged.
- Peer `statistics` and `capabilities` views follow "the pipe wins" as `| statistics` and `| capabilities` pipe operations rather than subcommands.
