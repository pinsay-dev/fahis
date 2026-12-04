// Command tsgen writes sdk/typescript/src/generated.ts from the MCP schemas and the test file schema.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/pinsay-dev/fahis/internal/mcp/schema"
	"github.com/pinsay-dev/fahis/internal/mcp/schema/tsgen"
)

func main() {
	out := flag.String("out", "sdk/typescript/src/generated.ts", "output file")
	testSchema := flag.String("test-schema", "schemas/test.v1.schema.json", "the test file schema")
	flag.Parse()
	if err := run(*out, *testSchema); err != nil {
		fmt.Fprintln(os.Stderr, "tsgen:", err)
		os.Exit(1)
	}
}

func run(out, testSchema string) error {
	defs, err := schema.Defs()
	if err != nil {
		return err
	}
	tools, err := schema.Tools()
	if err != nil {
		return err
	}
	ts, err := os.ReadFile(testSchema)
	if err != nil {
		return err
	}
	b, err := tsgen.Render(defs, tools, ts)
	if err != nil {
		return err
	}
	return os.WriteFile(out, b, 0o644)
}
