package scorium

// Entry is the evaluated configuration tree: what a host application
// receives after Evaluate runs. Distinct from Item (syntax) the way
// Value is distinct from Expr -- entries hold resolved values, not
// expressions still waiting to be evaluated. Deliberately an ordered
// slice, never a map -- the same node name can repeat, and a node
// carries an optional header, neither of which a plain map could
// represent.
type Entry interface {
	entryNode()
	EntrySpan() Span
}

type LeafEntry struct {
	Key   string
	Value Value
	Span  Span
}

func (*LeafEntry) entryNode()        {}
func (e *LeafEntry) EntrySpan() Span { return e.Span }

type NodeEntry struct {
	Name     string
	Header   *string // nil when the node has no header
	Children []Entry
	Span     Span
}

func (*NodeEntry) entryNode()        {}
func (e *NodeEntry) EntrySpan() Span { return e.Span }

type IncludeEntry struct {
	Path string
	Span Span
}

func (*IncludeEntry) entryNode()        {}
func (e *IncludeEntry) EntrySpan() Span { return e.Span }

// HostCallEntry is a standalone call to a *host*-registered function
// used as a full statement (not part of an assignment) -- matches
// scorium-rust's Entry::HostCall and scorium-js's hostCall entry kind.
// A call to a Scorium fn this way produces no such entry, only what the
// fn body itself emits. Host-integration entries are outside the
// 0.2.0 conformance corpus's scope (scorium-spec's conformance/README.md)
// -- this is an implementation capability, not conformance-mandated
// behavior, ported for consistency with the other two implementations.
type HostCallEntry struct {
	Name   string
	Args   []Value
	Result Value
	Span   Span
}

func (*HostCallEntry) entryNode()        {}
func (e *HostCallEntry) EntrySpan() Span { return e.Span }
