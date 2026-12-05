// Design: docs/architecture/config/syntax.md — where each statement of a parsed text sits
// Overview: parser.go — config parser core
// Related: parser_comments.go — commentScope.end is the one place a statement is recorded

package config

// StatementPosition is where one statement of a block sits in the text a
// recording parser read (Parser.RecordStatements).
type StatementPosition struct {
	// Name is the statement's keyword: a leaf, a container or a list name,
	// without the `inactive:` prefix a deactivated statement carries.
	Name string
	// FirstRow is the 1-based line the statement starts on with its own
	// comments: the line of its first leading comment, else Line. A block's
	// head comments, which a blank line detaches from its first statement,
	// belong to the block and come before FirstRow.
	FirstRow int
	// Line is the 1-based line of the statement's first word.
	Line int
	// Tree is the container or list entry the statement stored, nil for a
	// leaf. A list written as one block of several entries is one statement,
	// and Tree is then the last entry it stored.
	Tree *Tree
}

// RecordStatements makes Parse and ParseAt keep, for each block they read,
// the lines its statements sit on (Statements). A reader that must place a
// tree's statements in the text the tree was parsed from asks for it; every
// other parse pays nothing.
func (p *Parser) RecordStatements() {
	p.recording = true
}

// KeepRefusedValues makes Parse and ParseAt store a value the parser would
// refuse for its type or its YANG restrictions (a leaf, a member of a
// leaf-list, a value of a one-line list entry) as written: neither refused nor
// normalized. The tree and the record (RecordStatements) then hold every
// statement of a text the parser would refuse only for its values, such as a
// candidate an API client wrote with a value left to commit-time validation.
// A list key, a flag that is given a word, and every structural error are
// still refused.
//
// It serves a reader that only places a text's statements: the editor's
// validation hints in a view under a path. The tree it answers holds values
// the schema refuses, so it MUST NOT be saved, serialized for a consumer,
// diffed, applied or handed to a validator as the operator's config.
func (p *Parser) KeepRefusedValues() {
	p.keepRefusedValues = true
}

// refusesValue reports whether the parser refuses a value whose check
// answered refusal: whenever refusal is not nil, unless the parser keeps
// refused values (KeepRefusedValues), which then stores the value as written.
func (p *Parser) refusesValue(refusal error) bool {
	if refusal == nil {
		return false
	}
	return !p.keepRefusedValues
}

// Statements answers the statements of block in the order the text wrote
// them. block is a tree of the last parse: its root, a container or a list
// entry.
//
// recorded is false when the parser kept no record of block, and the caller
// then knows no line of it:
//
//   - the parser does not record (RecordStatements was not called);
//   - block holds no statement;
//   - block was not read statement by statement: a freeform or flex body, an
//     inline-list entry, an entry of a list written as rows of positional
//     values, and a container written on its statement's line without braces
//     (`next hop 192.0.2.1`), whose one statement is on the line its parent's
//     record gives the container.
//
// A container the text wrote as two blocks keeps the statements of the first
// block only, since the second is merged into it. The printers never write a
// container twice, so a text they wrote has no such block.
func (p *Parser) Statements(block *Tree) (statements []StatementPosition, recorded bool) {
	statements, recorded = p.statements[block]
	return statements, recorded
}

// recordStatement appends one statement of block to the record. It does
// nothing unless the parser records.
func (p *Parser) recordStatement(block *Tree, statement StatementPosition) {
	if !p.recording {
		return
	}
	if p.statements == nil {
		p.statements = make(map[*Tree][]StatementPosition)
	}
	p.statements[block] = append(p.statements[block], statement)
}
