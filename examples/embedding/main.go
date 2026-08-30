// Command embedding-example is a complete embedding of Scorium: parse a
// source string, evaluate it against a host runtime that registers a
// value and a function, validate the result against a schema, and
// inspect the evaluated tree.
//
// Run it with:
//
//	go run ./examples/embedding
//
// This mirrors what a real embedding application does -- only the host
// function and schema are toy ones. See docs/EMBEDDING.md for the full
// API surface. Mirrors scorium-rs's examples/embedding/src/main.rs and
// scorium-js's examples/embedding/main.ts.
package main

import (
	"fmt"
	"os"

	scorium "github.com/Scorium-lang/scorium-go"
	"github.com/Scorium-lang/scorium-go/schema"
)

// `environment` is a host-registered value and `double` is a
// host-registered function (see main) -- both reach expressions through
// the same registry.
const config = `
@base_port = 8000

server {
    host = localhost
    port = double(base_port)
    timeout = 5s
    enabled = environment == production
}
`

func main() {
	// 1. Parse: source text -> AST.
	doc, err := scorium.Parse(config, scorium.ParseOptions{SourceName: "<embedding-example>"})
	if err != nil {
		if se, ok := err.(*scorium.ScoriumError); ok {
			fmt.Fprintln(os.Stderr, se.Format())
		} else {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}

	// 2. Evaluate: AST -> typed entry tree, with host capabilities
	//    registered. double mirrors the other implementations' examples
	//    exactly (int or float, doubled).
	entries, err := scorium.Evaluate(doc, scorium.EvalOptions{
		HostValues: map[string]scorium.Value{
			"environment": scorium.StringValue("production"),
		},
		HostFunctions: map[string]scorium.HostFunction{
			"double": func(args []scorium.Value) (scorium.Value, error) {
				if len(args) == 0 {
					return scorium.Value{}, fmt.Errorf("double() expects one number")
				}
				switch args[0].Kind {
				case scorium.VInt:
					return scorium.IntValue(args[0].Int * 2), nil
				case scorium.VFloat:
					return scorium.FloatValue(args[0].Float * 2), nil
				default:
					return scorium.Value{}, fmt.Errorf("double() expects one number")
				}
			},
		},
	})
	if err != nil {
		if se, ok := err.(*scorium.ScoriumError); ok {
			fmt.Fprintln(os.Stderr, se.Format())
		} else {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}

	// 3. Validate against a schema the host application defines.
	sch := schema.NewSchemaBuilder().
		Node("server", schema.NewNodeSchemaBuilder().
			RequiredKey("host", schema.TypeString).
			RequiredKey("port", schema.TypeInteger).
			Key("timeout", schema.TypeDuration).
			Key("enabled", schema.TypeBoolean).
			Build()).
		Build()

	result := sch.Validate(entries)
	if result.IsValid() {
		fmt.Println("configuration is valid")
	} else {
		for _, e := range result.Errors {
			fmt.Fprintln(os.Stderr, e.Format())
		}
	}

	// 4. Inspect the evaluated tree. This is where a host would apply
	//    the configuration; here we just print it.
	fmt.Println("evaluated entries:")
	printEntries(entries, 1)

	// 5. The canonical formatter is available too, byte-identical
	//    across every conforming Scorium implementation for the same
	//    input.
	fmt.Println("canonical formatting:")
	fmt.Println(scorium.Format(doc, scorium.FormatOptions{IndentWidth: 4}))
}

func printEntries(entries []scorium.Entry, depth int) {
	indent := ""
	for range depth {
		indent += "  "
	}
	for _, e := range entries {
		switch v := e.(type) {
		case *scorium.LeafEntry:
			fmt.Printf("%s%s = %s\n", indent, v.Key, v.Value.String())
		case *scorium.NodeEntry:
			fmt.Printf("%s%s {\n", indent, v.Name)
			printEntries(v.Children, depth+1)
			fmt.Printf("%s}\n", indent)
		case *scorium.HostCallEntry:
			fmt.Printf("%s%s(...) -> %s\n", indent, v.Name, v.Result.String())
		case *scorium.IncludeEntry:
			fmt.Printf("%sinclude %q\n", indent, v.Path)
		}
	}
}
