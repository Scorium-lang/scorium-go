// Package schema is post-evaluation structural validation of an
// evaluated Entry tree against a declared schema -- a separate concern
// from language evaluation, kept its own package the way scorium-rs
// keeps scorium-schema a distinct crate: a consumer who only needs
// parse/evaluate/format shouldn't need to think about this API surface.
package schema

import (
	"fmt"
	"sort"

	scorium "github.com/Scorium-lang/scorium-go"
)

// ValueType is one of: BuiltinType, ListType, CustomType.
type ValueType interface{ valueTypeNode() }

// BuiltinType is one of the built-in schema value types. Float accepts
// an Int value too (implicit widening, matching scorium-rust's own
// numeric-widening rule); Any accepts any typed value.
type BuiltinType string

const (
	TypeString   BuiltinType = "string"
	TypeInteger  BuiltinType = "integer"
	TypeFloat    BuiltinType = "float"
	TypeBoolean  BuiltinType = "boolean"
	TypeColor    BuiltinType = "color"
	TypeDuration BuiltinType = "duration"
	TypeAny      BuiltinType = "any"
)

func (BuiltinType) valueTypeNode() {}

// ListType checks every element of a list value against Items.
type ListType struct{ Items ValueType }

func (ListType) valueTypeNode() {}

// ListOf builds a ListType.
func ListOf(items ValueType) ListType { return ListType{Items: items} }

// CustomType runs host-defined logic on an already-parsed Value. Ok
// false fails validation; Message, if non-empty, replaces the default
// "expected <name>, found <kind>" failure text.
//
// Scope note: a CustomType validates a value that already parsed as one
// of Scorium's core literals -- it does not add new lexer syntax.
// Bespoke literal *syntax* (a token shape the lexer parses directly for
// a host) is deferred; see docs/ROADMAP.md.
type CustomType struct {
	Name     string
	Validate func(v scorium.Value) (ok bool, message string)
}

func (CustomType) valueTypeNode() {}

// NewCustomType builds a CustomType.
func NewCustomType(name string, validate func(v scorium.Value) (ok bool, message string)) CustomType {
	return CustomType{Name: name, Validate: validate}
}

func typeName(vt ValueType) string {
	switch t := vt.(type) {
	case BuiltinType:
		return string(t)
	case ListType:
		return "list of " + typeName(t.Items)
	case CustomType:
		return t.Name
	}
	return "unknown"
}

// KeySchema is one leaf key's expected type and whether it's required.
type KeySchema struct {
	ValueType ValueType
	Required  bool
}

// HeaderValidator validates a node's header (nil when the node has
// none). Ok false fails validation; Message, if non-empty, replaces the
// default "header was rejected" text.
type HeaderValidator func(header *string) (ok bool, message string)

// DuplicateKeyPolicy controls what happens when a leaf key repeats
// within one node body.
type DuplicateKeyPolicy string

const (
	DuplicateError     DuplicateKeyPolicy = "error"
	DuplicateLastWins  DuplicateKeyPolicy = "last-wins"
	DuplicateFirstWins DuplicateKeyPolicy = "first-wins"
)

// NodeSchema is the schema for one node's body: its expected keys,
// child node schemas, and policies.
type NodeSchema struct {
	Keys               map[string]KeySchema
	Children           map[string]*NodeSchema
	AllowUnknownKeys   bool
	DuplicateKeyPolicy DuplicateKeyPolicy
	HeaderValidator    HeaderValidator
}

// NodeSchemaBuilder is a fluent builder for NodeSchema.
type NodeSchemaBuilder struct {
	ns *NodeSchema
}

// NewNodeSchemaBuilder starts building a NodeSchema.
func NewNodeSchemaBuilder() *NodeSchemaBuilder {
	return &NodeSchemaBuilder{ns: &NodeSchema{
		Keys:               map[string]KeySchema{},
		Children:           map[string]*NodeSchema{},
		DuplicateKeyPolicy: DuplicateError,
	}}
}

func (b *NodeSchemaBuilder) Key(name string, vt ValueType) *NodeSchemaBuilder {
	b.ns.Keys[name] = KeySchema{ValueType: vt}
	return b
}

func (b *NodeSchemaBuilder) RequiredKey(name string, vt ValueType) *NodeSchemaBuilder {
	b.ns.Keys[name] = KeySchema{ValueType: vt, Required: true}
	return b
}

func (b *NodeSchemaBuilder) Node(name string, child *NodeSchema) *NodeSchemaBuilder {
	b.ns.Children[name] = child
	return b
}

func (b *NodeSchemaBuilder) AllowUnknownKeys(allow bool) *NodeSchemaBuilder {
	b.ns.AllowUnknownKeys = allow
	return b
}

func (b *NodeSchemaBuilder) SetDuplicateKeyPolicy(policy DuplicateKeyPolicy) *NodeSchemaBuilder {
	b.ns.DuplicateKeyPolicy = policy
	return b
}

func (b *NodeSchemaBuilder) Header(v HeaderValidator) *NodeSchemaBuilder {
	b.ns.HeaderValidator = v
	return b
}

func (b *NodeSchemaBuilder) Build() *NodeSchema { return b.ns }

// Schema is the schema for a whole document: its expected top-level
// nodes and leaf keys.
type Schema struct {
	Nodes             map[string]*NodeSchema
	RootKeys          map[string]KeySchema
	AllowUnknownNodes bool
}

// SchemaBuilder is a fluent builder for Schema.
type SchemaBuilder struct {
	s *Schema
}

// NewSchemaBuilder starts building a Schema.
func NewSchemaBuilder() *SchemaBuilder {
	return &SchemaBuilder{s: &Schema{Nodes: map[string]*NodeSchema{}, RootKeys: map[string]KeySchema{}}}
}

func (b *SchemaBuilder) Node(name string, child *NodeSchema) *SchemaBuilder {
	b.s.Nodes[name] = child
	return b
}

func (b *SchemaBuilder) Key(name string, vt ValueType) *SchemaBuilder {
	b.s.RootKeys[name] = KeySchema{ValueType: vt}
	return b
}

func (b *SchemaBuilder) RequiredKey(name string, vt ValueType) *SchemaBuilder {
	b.s.RootKeys[name] = KeySchema{ValueType: vt, Required: true}
	return b
}

func (b *SchemaBuilder) AllowUnknownNodes(allow bool) *SchemaBuilder {
	b.s.AllowUnknownNodes = allow
	return b
}

func (b *SchemaBuilder) Build() *Schema { return b.s }

// ValidateOptions carries the original source, so a SchemaError can
// render a source excerpt via Format().
type ValidateOptions struct {
	Source *scorium.SourceFile
}

// SchemaError is one schema-validation failure. Embeds ScoriumError, so
// it carries a scorium::schema::* Code, a span, and a Format() renderer
// -- the same diagnostic contract every other scorium-go error follows.
type SchemaError struct {
	scorium.ScoriumError
	Suggestion   string
	Node         string
	Key          string
	FirstSpan    scorium.Span
	HasFirstSpan bool
}

// ValidationResult collects every problem Validate found -- not just the
// first.
type ValidationResult struct {
	Errors []*SchemaError
}

func (r *ValidationResult) IsValid() bool { return len(r.Errors) == 0 }

// Validate is the schema.Validate method; options is optional (Go has no
// default arguments) -- pass ValidateOptions{} when no source is
// available for rendered excerpts.
func (s *Schema) Validate(entries []scorium.Entry, options ...ValidateOptions) *ValidationResult {
	var opts ValidateOptions
	if len(options) > 0 {
		opts = options[0]
	}
	return Validate(s, entries, opts)
}

// Validate collects every problem in entries against schema -- not just
// the first.
func Validate(sch *Schema, entries []scorium.Entry, options ValidateOptions) *ValidationResult {
	var errors []*SchemaError
	rootSeen := map[string]bool{}
	requiredSeen := map[string]bool{}

	for _, entry := range entries {
		switch e := entry.(type) {
		case *scorium.NodeEntry:
			if nodeSchema, ok := sch.Nodes[e.Name]; ok {
				errors = append(errors, validateNode(e, nodeSchema, options)...)
			} else if !sch.AllowUnknownNodes {
				errors = append(errors, schemaErr("scorium::schema::unknown_node", "unknown node `"+e.Name+"`", e.Span, options,
					schemaErrOpts{suggestion: suggest(e.Name, keysOf(sch.Nodes))}))
			}
		case *scorium.LeafEntry:
			addDuplicateError(e, rootSeen, &errors, options, DuplicateError)
			requiredSeen[e.Key] = true
			keySchema, ok := sch.RootKeys[e.Key]
			if !ok {
				errors = append(errors, schemaErr("scorium::schema::unknown_key", "unknown key `"+e.Key+"`", e.Span, options,
					schemaErrOpts{node: "<document>", key: e.Key, suggestion: suggest(e.Key, keysOf2(sch.RootKeys))}))
			} else if msg := checkType(keySchema.ValueType, e.Value); msg != "" {
				errors = append(errors, schemaErr("scorium::schema::wrong_type", "wrong type for `"+e.Key+"`: "+msg, e.Span, options,
					schemaErrOpts{key: e.Key}))
			}
		}
	}

	var documentSpan scorium.Span
	if len(entries) > 0 {
		documentSpan = entries[0].EntrySpan()
	} else {
		documentSpan = scorium.Span{Start: 0, End: 1}
	}
	errors = append(errors, addMissingRequired(sch.RootKeys, requiredSeen, "<document>", documentSpan, options)...)
	return &ValidationResult{Errors: errors}
}

func validateNode(node *scorium.NodeEntry, sch *NodeSchema, options ValidateOptions) []*SchemaError {
	var errors []*SchemaError
	if sch.HeaderValidator != nil {
		ok, msg := sch.HeaderValidator(node.Header)
		if !ok {
			if msg == "" {
				msg = "header was rejected"
			}
			errors = append(errors, schemaErr("scorium::schema::invalid_header", "invalid header for node `"+node.Name+"`: "+msg, node.Span, options,
				schemaErrOpts{node: node.Name}))
		}
	}

	seen := map[string]bool{}
	requiredSeen := map[string]bool{}
	for _, child := range node.Children {
		switch c := child.(type) {
		case *scorium.LeafEntry:
			addDuplicateError(c, seen, &errors, options, sch.DuplicateKeyPolicy)
			requiredSeen[c.Key] = true
			keySchema, ok := sch.Keys[c.Key]
			if ok {
				if msg := checkType(keySchema.ValueType, c.Value); msg != "" {
					errors = append(errors, schemaErr("scorium::schema::wrong_type", "wrong type for `"+c.Key+"`: "+msg, c.Span, options,
						schemaErrOpts{key: c.Key}))
				}
			} else if !sch.AllowUnknownKeys {
				errors = append(errors, schemaErr("scorium::schema::unknown_key", "unknown key `"+c.Key+"`", c.Span, options,
					schemaErrOpts{node: node.Name, key: c.Key, suggestion: suggest(c.Key, keysOf2(sch.Keys))}))
			}
		case *scorium.NodeEntry:
			if childSchema, ok := sch.Children[c.Name]; ok {
				errors = append(errors, validateNode(c, childSchema, options)...)
			} else {
				errors = append(errors, schemaErr("scorium::schema::unknown_node", "unknown node `"+c.Name+"`", c.Span, options,
					schemaErrOpts{suggestion: suggest(c.Name, keysOf(sch.Children))}))
			}
		}
	}
	errors = append(errors, addMissingRequired(sch.Keys, requiredSeen, node.Name, node.Span, options)...)
	return errors
}

func checkType(expected ValueType, value scorium.Value) string {
	switch t := expected.(type) {
	case BuiltinType:
		if t == TypeAny {
			return ""
		}
		if t == TypeFloat && (value.Kind == scorium.VFloat || value.Kind == scorium.VInt) {
			return ""
		}
		expectedKind := builtinKind(t)
		if kindName(value.Kind) == expectedKind {
			return ""
		}
		return fmt.Sprintf("expected %s, found %s", t, value.TypeName())
	case ListType:
		if value.Kind != scorium.VList {
			return fmt.Sprintf("expected %s, found %s", typeName(expected), value.TypeName())
		}
		for _, item := range value.List {
			if msg := checkType(t.Items, item); msg != "" {
				return msg
			}
		}
		return ""
	case CustomType:
		ok, msg := t.Validate(value)
		if !ok {
			if msg != "" {
				return msg
			}
			return fmt.Sprintf("expected %s, found %s", t.Name, value.TypeName())
		}
		return ""
	}
	return ""
}

// builtinKind maps a BuiltinType to the Value.TypeName() it corresponds
// to ("integer" -> "int", "boolean" -> "bool"; everything else matches
// its own name already).
func builtinKind(t BuiltinType) string {
	switch t {
	case TypeInteger:
		return "int"
	case TypeBoolean:
		return "bool"
	default:
		return string(t)
	}
}

func kindName(k scorium.ValueKind) string {
	return (scorium.Value{Kind: k}).TypeName()
}

func addDuplicateError(entry *scorium.LeafEntry, seen map[string]bool, errors *[]*SchemaError, options ValidateOptions, policy DuplicateKeyPolicy) {
	if seen[entry.Key] {
		if policy == DuplicateError {
			*errors = append(*errors, schemaErr("scorium::schema::duplicate_key", "duplicate key `"+entry.Key+"`", entry.Span, options,
				schemaErrOpts{key: entry.Key}))
		}
		return
	}
	seen[entry.Key] = true
}

func addMissingRequired(keys map[string]KeySchema, seen map[string]bool, node string, span scorium.Span, options ValidateOptions) []*SchemaError {
	var errors []*SchemaError
	// Sorted for deterministic output -- Go map iteration order is
	// randomized, unlike scorium-js's Map insertion order.
	for _, key := range sortedKeys(keys) {
		if keys[key].Required && !seen[key] {
			errors = append(errors, schemaErr("scorium::schema::missing_required_key", "missing required key `"+key+"` in `"+node+"`", span, options,
				schemaErrOpts{node: node, key: key}))
		}
	}
	return errors
}

type schemaErrOpts struct {
	suggestion string
	node       string
	key        string
}

func schemaErr(code, message string, span scorium.Span, options ValidateOptions, opts schemaErrOpts) *SchemaError {
	se := &SchemaError{Suggestion: opts.suggestion, Node: opts.node, Key: opts.key}
	se.ScoriumError = scorium.ScoriumError{Code: code, Message: code + ": " + message}
	se.ScoriumError.AttachSpan(options.Source, span)
	return se
}

func suggest(name string, candidates []string) string {
	type match struct {
		candidate string
		distance  int
	}
	var best *match
	for _, candidate := range candidates {
		distance := levenshtein(name, candidate)
		maxLen := len(name)
		if len(candidate) > maxLen {
			maxLen = len(candidate)
		}
		if distance == 0 || distance > 2 || distance >= maxLen {
			continue
		}
		if best == nil || distance < best.distance {
			best = &match{candidate: candidate, distance: distance}
		}
	}
	if best == nil {
		return ""
	}
	return best.candidate
}

func levenshtein(left, right string) int {
	row := make([]int, len(right)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(left); i++ {
		previousDiagonal := row[0]
		row[0] = i
		for j := 1; j <= len(right); j++ {
			previous := row[j]
			cost := 1
			if left[i-1] == right[j-1] {
				cost = 0
			}
			min := row[j] + 1
			if row[j-1]+1 < min {
				min = row[j-1] + 1
			}
			if previousDiagonal+cost < min {
				min = previousDiagonal + cost
			}
			row[j] = min
			previousDiagonal = previous
		}
	}
	return row[len(right)]
}

func keysOf(m map[string]*NodeSchema) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func keysOf2(m map[string]KeySchema) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedKeys(m map[string]KeySchema) []string {
	return keysOf2(m)
}
