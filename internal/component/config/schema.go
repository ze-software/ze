// Design: docs/architecture/config/syntax.md — config parsing and loading
// Related: yang_schema.go — YANG-to-schema conversion
// Related: validators.go — custom schema validators
//
// Package config implements schema-driven configuration parsing.
//
// It supports multiple input formats (ExaBGP, set-style, KDL) that all
// validate against the same schema and produce the same Config output.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/env"
)

var (
	errBgpNodeNotFoundInSchema       = errors.New("bgp node not found in schema")
	errBgpIsNotAContainernode        = errors.New("bgp is not a ContainerNode")
	errCapabilityIsNotAContainernode = errors.New("capability is not a ContainerNode")
	errEmptyDuration                 = errors.New("empty duration")
	errNoNumberInDuration            = errors.New("no number in duration")
)

// ValueType represents the type of a leaf value.
type ValueType int

const (
	TypeString ValueType = iota
	TypeBool
	TypeUint16
	TypeUint32
	TypeUint64
	TypeIPv4
	TypeIPv6
	TypeIP       // IPv4 or IPv6
	TypePrefix   // CIDR prefix
	TypeDuration // time.Duration (e.g., "100ms", "5s")
	TypeInt      // signed integer
	TypeEmpty    // YANG "type empty": valueless presence flag (e.g. "no-default-route;")
	// TypeASN is an AS number, stored as a uint32 and typed by the ze-types
	// `asn` typedef. It is separate from TypeUint32 so that the dotted spelling
	// internal/core/bgp/asn defines is accepted HERE and nowhere else. A leaf
	// holding a bare 32-bit number keeps rejecting "1.10".
	TypeASN
	// TypeDecimal64 is a YANG decimal64 leaf (RFC 7950 Section 9.3): a
	// number with LeafNode.FractionDigits digits after the point, whose range
	// is compared as a decimal. Only a leaf and a union member take it
	// (markDecimal64); the value is stored as written.
	TypeDecimal64
)

func (t ValueType) String() string {
	switch t {
	case TypeString:
		return env.TypeString
	case TypeBool:
		return env.TypeBool
	case TypeUint16:
		return "uint16"
	case TypeUint32:
		return "uint32"
	case TypeUint64:
		return "uint64"
	case TypeIPv4:
		return "ipv4"
	case TypeIPv6:
		return "ipv6"
	case TypeIP:
		return "ip"
	case TypePrefix:
		return "prefix"
	case TypeDuration:
		return env.TypeDuration
	case TypeInt:
		return env.TypeInt
	case TypeEmpty:
		return valueTypeEmpty
	case TypeASN:
		return valueTypeASN
	case TypeDecimal64:
		return "decimal64"
	default:
		// Caller-supplied schema types are open; unnamed values render as unknown.
		return "unknown"
	}
}

// DisplayMode controls how sensitive values are shown in output.
type DisplayMode int

const (
	// DisplayEncode shows sensitive values as $9$-encoded (default).
	DisplayEncode DisplayMode = iota
	// DisplayStrip replaces sensitive values with /* SECRET-DATA */.
	DisplayStrip
	// DisplayPlain shows sensitive values as plaintext (internal use).
	DisplayPlain
)

// SecretDataPlaceholder is the replacement text for stripped sensitive values.
// It is declared in config/yang, where a refusal of a secret value shows it
// too, so the display and the refusal print one placeholder.
const SecretDataPlaceholder = configyang.SecretValuePlaceholder

// SensitiveKeys walks a schema tree and returns all leaf names marked ze:sensitive.
//
// It is the NARROW half, and `ze config dump` is what keeps it. That command
// writes a ze:sensitive value back as $9$, and a ze:bcrypt hash has no $9$
// form. A display mask reads SecretKeys (mask.go) instead.
func SensitiveKeys(schema *Schema) map[string]bool {
	keys := make(map[string]bool)
	collectLeafNames(schema.root, func(leaf *LeafNode) bool { return leaf.Sensitive }, keys)
	return keys
}

// collectLeafNames walks the schema and keeps the NAME of every leaf the
// predicate accepts. One walk serves both key sets, so a node kind reached by
// one is reached by the other.
func collectLeafNames(node Node, accept func(*LeafNode) bool, keys map[string]bool) {
	cp, ok := node.(ChildProvider)
	if !ok {
		return
	}
	for _, name := range cp.Children() {
		child := cp.Get(name)
		if leaf, ok := child.(*LeafNode); ok && accept(leaf) {
			keys[name] = true
		}
		collectLeafNames(child, accept, keys)
	}
}

// NodeKind represents the kind of schema node.
type NodeKind int

const (
	NodeLeaf NodeKind = iota
	NodeContainer
	NodeList
	NodeFreeform   // accepts "word word;" entries as key->true
	NodeFlex       // can be flag (;), value (word;), or block ({})
	NodeInlineList // list that supports inline: "route PREFIX attr val;"
)

// Node is the interface for all schema nodes.
type Node interface {
	Kind() NodeKind
}

// LeafNode represents a terminal value.
type LeafNode struct {
	Type         ValueType
	Default      string
	Sensitive    bool // ze:sensitive — value is a password/key, masked in display ($9$ reversible)
	Bcrypt       bool // ze:bcrypt — one-way password hash (bcrypt written, SHA-crypt kept as given); parser skips $9$ decode, commit bcrypt-hashes plaintext sibling
	Hidden       bool // ze:hidden — kept out of completion, the web editor and the annotated views; the file form still prints it
	Ephemeral    bool // ze:ephemeral — present in schema, not persisted to config file
	ReplaceWhole bool // ze:replace-whole — replaces an inherited leaf value wholesale
	// ConfigTemplate is ze:config-template — the value is configuration text
	// with placeholders, checked by CheckTemplateSources (template_text.go).
	ConfigTemplate bool
	Decorate       string   // ze:decorate — decorator name for display-time enrichment
	ShortHelp      string   // One-line summary from the ze:help extension, for tooltips/help
	Description    string   // Long explanation from the YANG description statement
	Enums          []string // Valid enum values in YANG declaration order (nil for non-enum types)
	// EnumHelp holds the one-line ze:help of each enum value, by name; a
	// value that declares none is absent (configyang.EnumValueSummaries).
	EnumHelp map[string]string
	// Format is the pattern's format in words, which a pattern refusal
	// shows in place of the regular expression (configyang.LeafValueFormat).
	Format         configyang.ValueFormat
	Ranges         []NumericRange // Valid numeric ranges from YANG range statements
	Lengths        []NumericRange // Valid string lengths from YANG length statements (characters, RFC 7950 Section 9.4.4)
	Patterns       []string       // Valid string patterns from YANG pattern statements
	PatternInverts []bool         // True for patterns with YANG modifier invert-match; nil means none inverted
	Union          []UnionMember  // Member types of a YANG union, in declared order; nil for any other type
	address        *addressType   // Compiled branch selector when a value may derive from zt:address
	// FractionDigits is the fraction-digits of a TypeDecimal64 leaf, the
	// digits a value may hold after the point; 0 for every other type.
	FractionDigits int
	Backend        []string       // ze:backend — supporting backends; nil = unrestricted (see backend_gate.go)
	Related        []*RelatedTool // ze:related — operator tools attached to this leaf (see related.go)

	// Constraint holds the error-message of the range, the length and each
	// pattern (RFC 7950 Section 7.5.4.1), which their refusals speak.
	Constraint configyang.ConstraintMessages
}

// UnionMember is one member type of a YANG union leaf: the type's name for the
// refusal an operator reads, and the restrictions a value is judged against.
type UnionMember struct {
	TypeName string
	Leaf     *LeafNode
}

// NumericRange is an inclusive numeric range constraint from YANG.
type NumericRange struct {
	Min string
	Max string
}

func (n *LeafNode) Kind() NodeKind { return NodeLeaf }

// ContainerNode represents a group of child nodes.
type ContainerNode struct {
	children        map[string]Node
	order           []string                // preserve definition order
	firstPassBranch bool                    // only selected first-pass descendants are present
	AllowUnknown    bool                    // accept arbitrary key-value pairs (ze:allow-unknown-fields)
	Hidden          bool                    // ze:hidden — kept out of completion, the web editor and the annotated views; the file form still prints it
	Ephemeral       bool                    // ze:ephemeral — present in schema, not persisted to config file
	Presence        bool                    // YANG presence container: accepts flag (;), value (word;), or block ({})
	Flatten         bool                    // ze:flatten — printed as "<container> <child> ..." rather than a nested block (see serialize_flatten.go)
	ReplaceWhole    bool                    // ze:replace-whole — replaces an inherited container wholesale instead of deep-merging
	ShortHelp       string                  // One-line summary from the ze:help extension, for tooltips
	Description     string                  // Long explanation from the YANG description statement
	Backend         []string                // ze:backend — supporting backends; nil = unrestricted (see backend_gate.go)
	Related         []*RelatedTool          // ze:related — operator tools attached to this container (see related.go)
	cases           choiceMembers           // the children a YANG choice holds, for ApplyDefaults (see schema_defaults.go)
	relocated       map[string]string       // child name -> this container's name, for children that moved to a top-level root of the same name (see relocated.go)
	retired         map[string]string       // retired leaf name -> its refusal hint (see retired_leaf.go)
	misplaced       map[string]string       // misplaced block name -> its refusal hint (see misplaced_block.go)
	otherOS         map[string]otherOSChild // child name -> the GOOS whose ze:os the build pruned it for, and the node it converted (see os_restricted.go)
}

func (n *ContainerNode) Kind() NodeKind { return NodeContainer }

// Has returns true if the container has a child with the given name.
func (n *ContainerNode) Has(name string) bool {
	_, ok := n.children[name]
	return ok
}

// Get returns a child node by name.
func (n *ContainerNode) Get(name string) Node {
	return n.children[name]
}

// Children returns all child names in definition order.
func (n *ContainerNode) Children() []string {
	return n.order
}

// ListNode represents a keyed collection of containers.
type ListNode struct {
	KeyType      ValueType
	KeyName      string         // YANG key name (empty = keyless list like update)
	KeyLeaf      *LeafNode      // Full YANG restrictions for the key leaf, when present
	DisplayKey   string         // ze:display-key leaf name for UI label (keyless lists)
	RowCodec     string         // ze:row-codec for compact entries, empty for ordinary positional fields
	Unique       [][]string     // YANG unique constraints: each sub-slice is leaf paths for one constraint
	Required     [][]string     // ze:required fields: must have value after config inheritance resolution
	Suggest      [][]string     // ze:suggest fields: shown in creation dialog but not mandatory
	Hidden       bool           // ze:hidden -- kept out of completion, the web editor and the annotated views; the file form still prints it
	Ephemeral    bool           // ze:ephemeral -- present in schema, not persisted to config file
	UserOrdered  bool           // YANG `ordered-by user` -- the entry order is part of the value, so the file form keeps it (listBlockKeys)
	Ordered      bool           // ze:ordered -- a sequence: an entry written under a key the list already holds is another entry, never a duplicate (allowsDuplicateParsedListEntries, keepsRepeatedEntries)
	Listener     bool           // ze:listener -- marks list as a network listener for port conflict detection
	Filter       bool           // ze:filter -- each entry is a named route policy filter instance (internal/component/policy)
	ReplaceWhole bool           // ze:replace-whole -- replaces an inherited keyed list entry wholesale instead of merging
	ShortHelp    string         // One-line summary from the ze:help extension, for tooltips
	Description  string         // Long explanation from the YANG description statement
	Backend      []string       // ze:backend -- supporting backends; nil = unrestricted (see backend_gate.go)
	Related      []*RelatedTool // ze:related -- operator tools attached to this list (see related.go)
	NoOverride   bool           // ze:no-override -- no configuration override replaces the list or an entry of it
	children     map[string]Node
	order        []string
	cases        choiceMembers           // the children a YANG choice holds, for ApplyDefaults (see schema_defaults.go)
	retired      map[string]string       // retired leaf name -> its refusal hint (see retired_leaf.go)
	misplaced    map[string]string       // misplaced block name -> its refusal hint (see misplaced_block.go)
	otherOS      map[string]otherOSChild // child name -> the GOOS whose ze:os the build pruned it for, and the node it converted (see os_restricted.go)
}

func (n *ListNode) Kind() NodeKind { return NodeList }

// Has returns true if the list entry has a child with the given name.
func (n *ListNode) Has(name string) bool {
	_, ok := n.children[name]
	return ok
}

// Get returns a child node by name.
func (n *ListNode) Get(name string) Node {
	return n.children[name]
}

// Children returns all child names in definition order.
func (n *ListNode) Children() []string {
	return n.order
}

// Schema holds the configuration schema definition.
type Schema struct {
	root *ContainerNode
	// sensitiveNames caches SensitiveKeys for the printers, which ask on
	// every print (encodeSecrets). Define and ExtendCapability clear it.
	sensitiveNames atomic.Pointer[map[string]bool]
	// templateNames caches the names of the ze:config-template leaves for the
	// display masks. Define and ExtendCapability clear it.
	templateNames atomic.Pointer[map[string]bool]
}

// templateLeafNames answers the name of every leaf the schema marks
// ze:config-template, computed once until the next Define or ExtendCapability.
// Another leaf can have such a name, so it only says that a tree without one
// holds no template. Safe for concurrent use.
func (s *Schema) templateLeafNames() map[string]bool {
	if names := s.templateNames.Load(); names != nil {
		return *names
	}
	names := make(map[string]bool)
	collectLeafNames(s.root, func(leaf *LeafNode) bool { return leaf.ConfigTemplate }, names)
	s.templateNames.Store(&names)
	return names
}

// sensitiveKeyNames answers SensitiveKeys(s), computed once until the next
// Define or ExtendCapability. Safe for concurrent use.
func (s *Schema) sensitiveKeyNames() map[string]bool {
	if names := s.sensitiveNames.Load(); names != nil {
		return *names
	}
	names := SensitiveKeys(s)
	s.sensitiveNames.Store(&names)
	return names
}

// NewSchema creates a new empty schema.
func NewSchema() *Schema {
	return &Schema{
		root: &ContainerNode{
			children: make(map[string]Node),
		},
	}
}

// Define installs a top-level node. Programmatic callers supply distinct
// names. The YANG loader checks ownership before projecting definitions here.
func (s *Schema) Define(name string, node Node) {
	if s.root.Has(name) {
		panic("BUG: config.Schema.Define called twice for " + name)
	}
	s.sensitiveNames.Store(nil)
	s.templateNames.Store(nil)
	s.root.children[name] = node
	s.root.order = append(s.root.order, name)
}

// Has returns true if the schema has a top-level node with the given name.
func (s *Schema) Has(name string) bool {
	return s.root.Has(name)
}

// Get returns a top-level node by name.
func (s *Schema) Get(name string) Node {
	return s.root.Get(name)
}

// Children returns all top-level node names in definition order.
func (s *Schema) Children() []string {
	return s.root.Children()
}

// LookupTokenPath resolves a path of CLI tokens to the schema node it names.
// It walks the schema alone, so it resolves a leaf as well as a container or a
// list, whether or not the tree holds a value there.
//
// The tokens are the operator's own, so the path interleaves a list's name with
// the key of one entry: `bgp peer 1.1.1.1 description`. A key names no schema
// node, so the walk steps over it. An entry can also be anonymous (written with
// no key at all) or a schema-only path, and the two cases are told apart by
// ListAddressLen (the same rule as ListPathStep): when the next token matches a
// child of a keyed list, it is still stepped over as a key if the token after
// it names a child of the list rather than a direct child of that matched node.
// A multi-leaf key's whole address (`fe80::b interface zbl1`) is stepped over
// by the codec's left-to-right rule (ListAddressLen).
//
// Lookup is the sibling for a slash-joined path with no keys in it.
//
// It answers nil when the schema is nil, when a token names no child, and when
// the path continues past a node that holds no children.
func (s *Schema) LookupTokenPath(path []string) Node {
	if s == nil || len(path) == 0 {
		return nil
	}

	var current ChildProvider = s
	var node Node

	for i := 0; i < len(path); {
		node = current.Get(path[i])
		if node == nil {
			return nil
		}
		i++

		if list, isList := node.(*ListNode); isList {
			// Step over the entry address, a multi-leaf key's pairs included,
			// by the codec's rule (none when a child name follows the list).
			i += ListAddressLen(list, path[i:])
		}
		if i == len(path) {
			break
		}

		next, hasChildren := node.(ChildProvider)
		if !hasChildren {
			return nil
		}
		current = next
	}

	return node
}

// schemaKeywords walks a CLI token path against the schema and returns the
// schema-node keywords with list entry addresses stripped, using the same
// ListAddressLen stepping rule as LookupTokenPath. ok is false when a token
// does not resolve in the schema.
func (s *Schema) schemaKeywords(path []string) ([]string, bool) {
	if len(path) == 0 {
		return nil, true
	}
	if s == nil {
		return nil, false
	}

	var current ChildProvider = s
	keywords := make([]string, 0, len(path))

	for i := 0; i < len(path); {
		name := path[i]
		node := current.Get(name)
		if node == nil {
			return nil, false
		}
		keywords = append(keywords, name)
		i++

		if list, isList := node.(*ListNode); isList {
			i += ListAddressLen(list, path[i:])
		}
		if i == len(path) {
			break
		}

		next, hasChildren := node.(ChildProvider)
		if !hasChildren {
			return nil, false
		}
		current = next
	}

	return keywords, true
}

// Lookup finds a node by path (e.g., "bgp/peer/timer").
func (s *Schema) Lookup(path string) (Node, error) {
	parts := SplitPath(path)
	var current Node = s.root

	for _, part := range parts {
		switch n := current.(type) {
		case *ContainerNode:
			child := n.Get(part)
			if child == nil {
				return nil, fmt.Errorf("unknown path element: %s", part)
			}
			current = child
		case *ListNode:
			child := n.Get(part)
			if child == nil {
				return nil, fmt.Errorf("unknown path element: %s", part)
			}
			current = child
		case *LeafNode:
			return nil, fmt.Errorf("cannot traverse into leaf at: %s", part)
		default:
			return nil, fmt.Errorf("unknown node type at: %s", part)
		}
	}

	return current, nil
}

// ExtendCapability adds a capability sub-block to the schema at runtime.
// Used by plugins to declare their config schema extensions.
// Extends standalone peers (bgp.peer), grouped peers (bgp.group.peer),
// and group-level capability (bgp.group).
func (s *Schema) ExtendCapability(name string, fields ...FieldDef) error {
	s.sensitiveNames.Store(nil)
	s.templateNames.Store(nil)
	bgpNode := s.Get("bgp")
	if bgpNode == nil {
		return errBgpNodeNotFoundInSchema
	}

	bgpContainer, ok := bgpNode.(*ContainerNode)
	if !ok {
		return errBgpIsNotAContainernode
	}

	// Extend standalone peers: bgp.peer.capability
	if err := s.extendPeerListCapability(bgpContainer, "peer", name, fields); err != nil {
		return err
	}

	// Extend grouped peers: bgp.group.*.peer.capability
	s.extendGroupPeerCapability(bgpContainer, name, fields)

	// Extend group-level: bgp.group.capability
	s.extendGroupCapability(bgpContainer, name, fields)

	return nil
}

// extendPeerListCapability adds a capability to a peer list's session > capability container.
func (s *Schema) extendPeerListCapability(parent *ContainerNode, listName, capName string, fields []FieldDef) error {
	peerNode := parent.Get(listName)
	if peerNode == nil {
		return fmt.Errorf("%s node not found in schema", listName)
	}

	listNode, ok := peerNode.(*ListNode)
	if !ok {
		return fmt.Errorf("%s is not a ListNode", listName)
	}

	sessionNode := listNode.Get("session")
	if sessionNode == nil {
		return fmt.Errorf("session node not found in %s schema", listName)
	}

	sessionContainer, ok := sessionNode.(*ContainerNode)
	if !ok {
		return fmt.Errorf("session is not a ContainerNode in %s schema", listName)
	}

	capNode := sessionContainer.Get("capability")
	if capNode == nil {
		return fmt.Errorf("capability node not found in %s > session schema", listName)
	}

	container, ok := capNode.(*ContainerNode)
	if !ok {
		return errCapabilityIsNotAContainernode
	}

	container.children[capName] = Flex(fields...)
	container.order = append(container.order, capName)

	return nil
}

// extendGroupPeerCapability extends capability schema in group peer lists (session > capability).
func (s *Schema) extendGroupPeerCapability(bgpContainer *ContainerNode, name string, fields []FieldDef) {
	groupNode := bgpContainer.Get("group")
	if groupNode == nil {
		return
	}

	groupList, ok := groupNode.(*ListNode)
	if !ok {
		return
	}

	// Group list's child "peer" contains the nested peer list.
	peerNode := groupList.Get("peer")
	if peerNode == nil {
		return
	}

	peerList, ok := peerNode.(*ListNode)
	if !ok {
		return
	}

	sessionNode := peerList.Get("session")
	if sessionNode == nil {
		return
	}

	sessionContainer, ok := sessionNode.(*ContainerNode)
	if !ok {
		return
	}

	capNode := sessionContainer.Get("capability")
	if capNode == nil {
		return
	}

	if capContainer, ok := capNode.(*ContainerNode); ok {
		capContainer.children[name] = Flex(fields...)
		capContainer.order = append(capContainer.order, name)
	}
}

// extendGroupCapability extends capability schema at the group level (bgp.group.session.capability).
func (s *Schema) extendGroupCapability(bgpContainer *ContainerNode, name string, fields []FieldDef) {
	groupNode := bgpContainer.Get("group")
	if groupNode == nil {
		return
	}

	groupList, ok := groupNode.(*ListNode)
	if !ok {
		return
	}

	sessionNode := groupList.Get("session")
	if sessionNode == nil {
		return
	}

	sessionContainer, ok := sessionNode.(*ContainerNode)
	if !ok {
		return
	}

	capNode := sessionContainer.Get("capability")
	if capNode == nil {
		return
	}

	if capContainer, ok := capNode.(*ContainerNode); ok {
		capContainer.children[name] = Flex(fields...)
		capContainer.order = append(capContainer.order, name)
	}
}

// Field is a helper for defining container/list children.
type FieldDef struct {
	Name string
	Node Node
}

// Field creates a field definition.
func Field(name string, node Node) FieldDef {
	return FieldDef{Name: name, Node: node}
}

// Leaf creates a leaf node with the given type.
func Leaf(typ ValueType) *LeafNode {
	return &LeafNode{Type: typ}
}

// LeafWithDefault creates a leaf node with a default value.
func LeafWithDefault(typ ValueType, def string) *LeafNode {
	return &LeafNode{Type: typ, Default: def}
}

// Container creates a container node with the given children.
func Container(fields ...FieldDef) *ContainerNode {
	c := &ContainerNode{
		children: make(map[string]Node),
	}
	for _, f := range fields {
		c.children[f.Name] = f.Node
		c.order = append(c.order, f.Name)
	}
	return c
}

// List creates a list node with the given key type and children.
func List(keyType ValueType, fields ...FieldDef) *ListNode {
	l := &ListNode{
		KeyType:  keyType,
		children: make(map[string]Node),
	}
	for _, f := range fields {
		l.children[f.Name] = f.Node
		l.order = append(l.order, f.Name)
	}
	return l
}

// FreeformNode accepts "word word ...;" entries, storing as "word word" -> true.
// Used for family { ipv4/unicast; ipv6/unicast; }.
type FreeformNode struct{}

func (n *FreeformNode) Kind() NodeKind { return NodeFreeform }

// Freeform creates a freeform node.
func Freeform() *FreeformNode {
	return &FreeformNode{}
}

// MultiLeafNode accepts multiple words until semicolon: "word word word;".
type MultiLeafNode struct {
	Type ValueType
	// Enums holds the accepted values in YANG declaration order when the
	// type is an enumeration, nil otherwise; EnumHelp their ze:help by name.
	Enums    []string
	EnumHelp map[string]string
	// Format is the pattern's format in words (configyang.LeafValueFormat).
	Format         configyang.ValueFormat
	Patterns       []string
	PatternInverts []bool
	// Native type restrictions mirror LeafNode and are judged by memberLeaf.
	Ranges         []NumericRange
	Lengths        []NumericRange
	Union          []UnionMember
	address        *addressType
	FractionDigits int
	// Constraint holds the error-messages of the native restrictions.
	Constraint configyang.ConstraintMessages
	// ReplaceWhole marks this multi-leaf as replacing an inherited value whole.
	ReplaceWhole bool
}

func (n *MultiLeafNode) Kind() NodeKind { return NodeLeaf }

// multiLeaf creates a string multi-word leaf node.
func multiLeaf() *MultiLeafNode {
	return &MultiLeafNode{Type: TypeString}
}

// BracketLeafListNode accepts [ item item ... ] syntax for leaf-list.
// Maps to YANG leaf-list with ze:syntax "bracket".
type BracketLeafListNode struct {
	Type ValueType
	// Enums holds the accepted values in YANG declaration order when the
	// type is an enumeration, nil otherwise; EnumHelp their ze:help by name.
	Enums    []string
	EnumHelp map[string]string
	// Format is the pattern's format in words (configyang.LeafValueFormat).
	Format         configyang.ValueFormat
	Patterns       []string
	PatternInverts []bool
	// Native type restrictions mirror LeafNode and are judged by memberLeaf.
	Ranges         []NumericRange
	Lengths        []NumericRange
	Union          []UnionMember
	address        *addressType
	FractionDigits int
	// Constraint holds the error-messages of the native restrictions.
	Constraint configyang.ConstraintMessages
	// Ordered marks this leaf-list as an ordered SEQUENCE whose duplicate values
	// are meaningful rather than a set. Set from the ze:ordered YANG extension;
	// the parser preserves duplicates instead of deduplicating. See
	// Tree.AppendSequence.
	Ordered      bool
	rejectsEmpty bool // The reference source must see an explicit empty list.
	Ephemeral    bool // ze:ephemeral -- present in schema, not persisted to config file
	// ReplaceWhole marks this leaf-list as replacing an inherited value whole.
	ReplaceWhole bool
}

func (n *BracketLeafListNode) Kind() NodeKind { return NodeLeaf }

// bracketLeafList creates a bracket-syntax leaf-list node.
func bracketLeafList(typ ValueType) *BracketLeafListNode {
	return &BracketLeafListNode{Type: typ}
}

// ValueOrArrayNode accepts either "value;" or "[ item item ... ];" syntax.
// Stores result as space-separated string in both cases.
type ValueOrArrayNode struct {
	Type        ValueType
	ValidValues []string // If non-nil, each item must be one of these values (YANG enum), in declaration order
	// EnumHelp holds the ze:help of each ValidValues entry, by name.
	EnumHelp map[string]string
	// Format is the pattern's format in words (configyang.LeafValueFormat).
	Format         configyang.ValueFormat
	Patterns       []string
	PatternInverts []bool
	// Native type restrictions mirror LeafNode and are judged by memberLeaf.
	Ranges         []NumericRange
	Lengths        []NumericRange
	Union          []UnionMember
	address        *addressType
	FractionDigits int
	// Constraint holds the error-messages of the native restrictions.
	Constraint configyang.ConstraintMessages
	// Ordered marks this leaf-list as an ordered SEQUENCE whose duplicate values
	// are meaningful (AS_PATH prepends, MPLS label stacks) rather than a set. Set
	// from the ze:ordered YANG extension; the parser preserves duplicates instead
	// of deduplicating. See Tree.AppendSequence.
	Ordered      bool
	rejectsEmpty bool // The reference source must see an explicit empty list.
	Ephemeral    bool // ze:ephemeral -- present in schema, not persisted to config file
	// ReplaceWhole marks this leaf-list as replacing an inherited value whole.
	ReplaceWhole bool
}

// RejectsEmptyList reports whether a leaf-list must stay present for the
// reference walk when its last member is removed.
func RejectsEmptyList(node Node) bool {
	switch n := node.(type) {
	case *ValueOrArrayNode:
		return n.rejectsEmpty
	case *BracketLeafListNode:
		return n.rejectsEmpty
	}
	return false
}

// IsReplaceWhole reports whether n carries the ze:replace-whole marker.
func IsReplaceWhole(n Node) bool {
	switch v := n.(type) {
	case *ContainerNode:
		return v.ReplaceWhole
	case *ListNode:
		return v.ReplaceWhole
	case *LeafNode:
		return v.ReplaceWhole
	case *ValueOrArrayNode:
		return v.ReplaceWhole
	case *BracketLeafListNode:
		return v.ReplaceWhole
	case *MultiLeafNode:
		return v.ReplaceWhole
	default:
		return false
	}
}

func (n *ValueOrArrayNode) Kind() NodeKind { return NodeLeaf }

// valueOrArray creates a node that accepts either a single value or bracketed list.
func valueOrArray(typ ValueType) *ValueOrArrayNode {
	return &ValueOrArrayNode{Type: typ}
}

// FlexNode can be a flag (;), value (word;), or block ({}).
// Used for capabilities like graceful-restart which support all three forms.
//
// A named block (`vpls site5 { }`) is always an entry of the list of that
// name. A nameless block (`vpls { }`) merges into one container, unless the
// node is a sequence (Ordered): then it is an entry too, under KeyDefault.
type FlexNode struct {
	children map[string]Node
	order    []string
	Backend  []string // ze:backend -- supporting backends; nil = unrestricted (see backend_gate.go)
	Ordered  bool     // ze:ordered -- a sequence: each nameless block is an entry of its own, never merged into the block before it (parseFlex, keepsRepeatedEntries)
}

func (n *FlexNode) Kind() NodeKind { return NodeFlex }

// Has returns true if the flex node has a child with the given name.
func (n *FlexNode) Has(name string) bool {
	_, ok := n.children[name]
	return ok
}

// Get returns a child node by name.
func (n *FlexNode) Get(name string) Node {
	return n.children[name]
}

// Children returns all child names in definition order.
func (n *FlexNode) Children() []string {
	return n.order
}

// Flex creates a flex node with optional children for block mode.
func Flex(fields ...FieldDef) *FlexNode {
	f := &FlexNode{
		children: make(map[string]Node),
	}
	for _, field := range fields {
		f.children[field.Name] = field.Node
		f.order = append(f.order, field.Name)
	}
	return f
}

// InlineListNode is a list that supports inline attribute syntax.
// e.g., "route 10.0.0.0/8 next-hop 1.1.1.1;" or "route 10.0.0.0/8 { next-hop 1.1.1.1; }".
type InlineListNode struct {
	KeyType  ValueType
	children map[string]Node
	order    []string
	Ordered  bool     // ze:ordered -- sequence semantics, keeps repeated keys on parse and merge
	Backend  []string // ze:backend -- supporting backends; nil = unrestricted (see backend_gate.go)
}

func (n *InlineListNode) Kind() NodeKind { return NodeInlineList }

// Has returns true if the list entry has a child with the given name.
func (n *InlineListNode) Has(name string) bool {
	_, ok := n.children[name]
	return ok
}

// Get returns a child node by name.
func (n *InlineListNode) Get(name string) Node {
	return n.children[name]
}

// Children returns all child names in definition order.
func (n *InlineListNode) Children() []string {
	return n.order
}

// InlineList creates an inline list node.
func InlineList(keyType ValueType, fields ...FieldDef) *InlineListNode {
	l := &InlineListNode{
		KeyType:  keyType,
		children: make(map[string]Node),
	}
	for _, f := range fields {
		l.children[f.Name] = f.Node
		l.order = append(l.order, f.Name)
	}
	return l
}

// ValidateValue validates a string value against a type.
func ValidateValue(typ ValueType, value string) error {
	switch typ {
	case TypeString:
		return nil

	case TypeBool:
		// enable and disable are the config spelling of true and false;
		// NormalizeLeafValue rewrites them before the tree stores the value.
		// A capability mode (require, refuse) is an enumeration of its own
		// (ze-bgp-conf.yang, typedef capability-mode) and no boolean takes it.
		if value != configTrue && value != configFalse && value != configEnable && value != configDisable {
			return fmt.Errorf("invalid bool: %q (expected true/false/enable/disable)", value)
		}
		return nil

	case TypeUint16:
		n, err := strconv.ParseUint(value, 10, 16)
		if err != nil {
			return fmt.Errorf("invalid uint16: %q", value)
		}
		if n > 65535 {
			return fmt.Errorf("uint16 overflow: %s", value)
		}
		return nil

	case TypeUint32:
		_, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			return fmt.Errorf("invalid uint32: %q", value)
		}
		return nil

	case TypeUint64:
		_, err := strconv.ParseUint(value, 10, 64)
		if err != nil {
			return fmt.Errorf("invalid uint64: %q", value)
		}
		return nil

	case TypeASN:
		// An AS number is typed in any of the three notations, and asn.Parse
		// is the only reader of them. NormalizeLeafValue rewrites the accepted
		// value to its decimal form before the tree stores it.
		if _, err := asn.Parse(value); err != nil {
			return err
		}
		return nil

	case TypeIPv4:
		addr, err := netip.ParseAddr(value)
		if err != nil || !addr.Is4() {
			return fmt.Errorf("invalid IPv4: %q", value)
		}
		return nil

	case TypeIPv6:
		addr, err := netip.ParseAddr(value)
		if err != nil || !addr.Is6() {
			return fmt.Errorf("invalid IPv6: %q", value)
		}
		return nil

	case TypeIP:
		_, err := netip.ParseAddr(value)
		if err != nil {
			return fmt.Errorf("invalid IP: %q", value)
		}
		return nil

	case TypePrefix:
		// Try as prefix first
		_, err := netip.ParsePrefix(value)
		if err != nil {
			// Try as plain IP (host route /32 or /128)
			_, err2 := netip.ParseAddr(value)
			if err2 != nil {
				return fmt.Errorf("invalid prefix: %q", value)
			}
		}
		return nil

	case TypeDuration:
		// Accept "0" as valid (means 0 duration)
		if value == "0" {
			return nil
		}
		// Validate Go duration format (e.g., "100ms", "5s", "1m30s")
		_, err := parseDuration(value)
		if err != nil {
			return fmt.Errorf("invalid duration: %q (expected format like 100ms, 5s)", value)
		}
		return nil

	case TypeInt:
		_, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("invalid int: %q", value)
		}
		return nil

	case TypeEmpty:
		// "type empty" leaves are valueless presence flags; the parser stores
		// configTrue on presence. Anything else is a malformed flag.
		if value != configTrue {
			return fmt.Errorf("invalid empty flag: %q (presence flag takes no value)", value)
		}
		return nil

	case TypeDecimal64:
		// The type alone fixes no fraction digits; a leaf's are judged by
		// ValidateLeafValue, which holds them.
		if !configyang.IsDecimal64Lexical(value) {
			return fmt.Errorf("expected decimal64, got %q", value)
		}
		return nil

	default:
		// Caller-supplied schema types are open; reject types without a validator.
		return fmt.Errorf("unknown type: %v", typ)
	}
}

// parseDuration parses a duration string like "100ms", "5s", "0.5s".
// Returns the duration in nanoseconds for validation purposes.
func parseDuration(s string) (int64, error) {
	// Handle simple cases manually to avoid importing time in schema
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, errEmptyDuration
	}

	// Find where the number ends and unit begins
	i := 0
	for i < len(s) && (s[i] == '.' || (s[i] >= '0' && s[i] <= '9')) {
		i++
	}
	if i == 0 {
		return 0, errNoNumberInDuration
	}

	numStr := s[:i]
	unit := s[i:]

	// Parse number (can be float)
	num, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return 0, err
	}

	// Convert based on unit
	var multiplier float64
	switch unit {
	case "", "ns":
		multiplier = 1
	case "us", "µs":
		multiplier = 1000
	case "ms":
		multiplier = 1000000
	case "s":
		multiplier = 1000000000
	case "m":
		multiplier = 60 * 1000000000
	case "h":
		multiplier = 3600 * 1000000000
	default:
		return 0, fmt.Errorf("unknown unit: %s", unit)
	}

	return int64(num * multiplier), nil
}

// normalizeEnableBool converts enable/disable to true/false.
func normalizeEnableBool(value string) string {
	switch value {
	case configEnable:
		return configTrue
	case configDisable:
		return configFalse
	default:
		return value
	}
}
