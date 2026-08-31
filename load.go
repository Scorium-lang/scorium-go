package scorium

import (
	"os"
	"path/filepath"
)

// LoadedScorium is the parsed document and its evaluated entry tree.
type LoadedScorium struct {
	Document *Document
	Entries  []Entry
}

// LoadSourceOptions configures LoadSource. EvalOptions is applied during
// evaluation; SourceName is retained for diagnostics.
type LoadSourceOptions struct {
	SourceName string
	EvalOptions
}

// LoadFile reads, parses, and evaluates a Scorium file. Relative includes are
// resolved from the file's directory unless BaseDir is explicitly supplied.
func LoadFile(path string, options EvalOptions) (*LoadedScorium, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if options.BaseDir == "" {
		options.BaseDir = filepath.Dir(path)
	}
	return LoadSource(string(data), LoadSourceOptions{SourceName: path, EvalOptions: options})
}

// LoadSource parses and evaluates in-memory source while retaining a useful
// diagnostic name.
func LoadSource(source string, options LoadSourceOptions) (*LoadedScorium, error) {
	name := options.SourceName
	if name == "" {
		name = "<inline>"
	}
	document, err := Parse(source, ParseOptions{SourceName: name})
	if err != nil {
		return nil, err
	}
	entries, err := Evaluate(document, options.EvalOptions)
	if err != nil {
		return nil, err
	}
	return &LoadedScorium{Document: document, Entries: entries}, nil
}
