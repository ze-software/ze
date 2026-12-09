// Design: docs/architecture/core-design.md — shared BGP types

package types

// ContentConfig controls HOW messages are formatted (encoding + format).
// Separated from message type subscriptions (WHAT) per API design.
//
// An event carries every path attribute and every address family of its
// message: no surface selects a subset (docs/architecture/api/architecture.md,
// "Attribute and Family Selection").
type ContentConfig struct {
	Encoding string // "json" | "text" (default: "text")
	Format   string // "parsed" | "raw" | "full" (default: "parsed")
}

// WithDefaults returns a ContentConfig with default values applied.
func (c ContentConfig) WithDefaults() ContentConfig {
	if c.Encoding == "" {
		c.Encoding = "text"
	}
	if c.Format == "" {
		c.Format = "parsed"
	}
	return c
}
