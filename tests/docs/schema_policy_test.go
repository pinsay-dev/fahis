package docs_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// TestSchemaPolicy checks the refusals in docs/en/schema-policy.md: schema 1 rejects unknown fields, and a reader
// refuses a newer schema version. Each refusal must fail with INVALID_INPUT.
func TestSchemaPolicy(t *testing.T) {
	t.Run("config unknown top-level field", func(t *testing.T) {
		assertConfigRefused(t, `{"schemaVersion": 1, "unknownField": true}`)
	})
	t.Run("config schemaVersion 2", func(t *testing.T) {
		assertConfigRefused(t, `{"schemaVersion": 2}`)
	})
	t.Run("yaml test unknown key", func(t *testing.T) {
		doc := "schemaVersion: 1\nunknownKey: true\n" + validTestBody
		assertTestRefused(t, doc)
	})
	t.Run("yaml test schemaVersion 2", func(t *testing.T) {
		doc := "schemaVersion: 2\n" + validTestBody
		assertTestRefused(t, doc)
	})
}

const validTestBody = "name: T\nstatus: validated\nplatforms: [android]\napp:\n  android: com.example.app\n" +
	"steps:\n  - id: a\n    assert:\n      predicate: {kind: exists, selector: {role: button}}\n"

func assertConfigRefused(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "fahis.config.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	env := func(key string) string {
		if key == "FAHIS_HOME" {
			return home
		}
		return ""
	}
	_, err := config.Load(config.Options{ExplicitPath: path, Env: env})
	if err == nil {
		t.Fatalf("config %s was accepted, want INVALID_INPUT", body)
	}
	if got := errcode.CodeOf(err); got != errcode.InvalidInput {
		t.Fatalf("config %s: code = %q, want %q (err: %v)", body, got, errcode.InvalidInput, err)
	}
}

func assertTestRefused(t *testing.T, doc string) {
	t.Helper()
	_, err := testspec.Parse([]byte(doc), "schema-policy.fahis.yaml")
	if err == nil {
		t.Fatalf("yaml test was accepted, want INVALID_INPUT:\n%s", doc)
	}
	if got := errcode.CodeOf(err); got != errcode.InvalidInput {
		t.Fatalf("yaml test: code = %q, want %q (err: %v)", got, errcode.InvalidInput, err)
	}
}
