# Validate website configurations with Ze

On 21 December 2026 Thomas asked to make sure the configurations on the
site go through Ze verification. This follows the rollout of the feature
catalogue and the linked operator guides.

The existing publication check owns this work. It passes the settings in
each marked daemon example to the Linux Ze binary from the checkout.
Laptop AI profiles use the parser that reads `ai.conf` in the CLI. The
check reads the pages that visitors can copy, identifies the source and
page of missing examples, and leaves numbered release snapshots intact.

The [authoring guide](../../docs/contributing/gh-pages.md#check-configuration-examples-before-publication)
describes the supported fence labels and their limits. An excerpt may
need an enclosing peer or interface, a redacted secret or a plugin
declaration. The helpers supply only the prerequisites for validation.
A successful check covers configuration acceptance. It does not exercise
a router, log in to a service or establish a working connection.
