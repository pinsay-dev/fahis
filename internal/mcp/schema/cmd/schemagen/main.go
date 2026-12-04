// Command schemagen writes the generated JSON Schemas under -out (SPEC §10.1).
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pinsay-dev/fahis/internal/mcp/schema"
)

func main() {
	out := flag.String("out", "schemas", "output directory")
	flag.Parse()
	if err := run(*out); err != nil {
		fmt.Fprintln(os.Stderr, "schemagen:", err)
		os.Exit(1)
	}
}

func run(out string) error {
	files, err := schema.Generate()
	if err != nil {
		return err
	}
	for rel, b := range files {
		p := filepath.Join(out, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(filepath.Join(out, "mcp"))
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if _, ok := files["mcp/"+e.Name()]; !ok {
			if err := os.Remove(filepath.Join(out, "mcp", e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}
