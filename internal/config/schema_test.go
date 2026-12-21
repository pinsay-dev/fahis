package config

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const configSchemaPath = "../../schemas/config.v1.schema.json"

// configFixtureCase is one row of the fixture table. path names a file under testdata/config; rows with an empty path
// are inline documents written to a temporary fahis.config.json (shape-invalid files are kept out of testdata).
// loadOK: config.Load accepts the file (no discovery, FAHIS_HOME empty). schemaOK: the file validates against
// schemas/config.v1.schema.json. shape: rejected for a shape reason (unknown field, wrong type, bad enum, missing
// required field), which the schema must always reject. Cross-field rules stay with Validate and are listed as
// schemaOK true with loadOK false.
type configFixtureCase struct {
	name     string
	path     string
	content  string
	loadOK   bool
	schemaOK bool
	shape    bool
	reason   string
}

var configFixtureCases = []configFixtureCase{
	{name: "full example", path: "full.json", loadOK: true, schemaOK: true, reason: "SPEC section 6 example"},
	{name: "testingbot valid", path: "testingbot-valid.json", loadOK: true, schemaOK: true,
		reason: "a TestingBot target with appFile and device"},
	{name: "testingbot unknown field", path: "testingbot-unknown-field.json", shape: true,
		reason: "unknown member inside testingbot"},
	{name: "empty layer", content: `{}`, loadOK: true, schemaOK: true, reason: "every field is optional in a layer"},
	{name: "workers integer", content: `{"resources":{"workers":4}}`, loadOK: true, schemaOK: true,
		reason: "resources.workers may be an integer 1..64"},
	{name: "workers numeric string", content: `{"resources":{"workers":"4"}}`, loadOK: true, schemaOK: true,
		reason: "resources.workers may be a canonical integer string"},
	{name: "unknown top-level field", content: `{"extra":true}`, shape: true,
		reason: "unknown field (strictjson rejects it)"},
	{name: "unknown nested field", content: `{"privacy":{"screenshot":"off"}}`, shape: true,
		reason: "unknown field in privacy"},
	{name: "wrong type timeout", content: `{"timeouts":{"actionMs":"10000"}}`, shape: true,
		reason: "timeouts.actionMs must be an integer"},
	{name: "bad screenshots enum", content: `{"privacy":{"screenshots":"on"}}`, shape: true,
		reason: "privacy.screenshots is off, masked or explicit"},
	{name: "bad language enum", content: `{"language":"fr"}`, shape: true,
		reason: "language is ar or en"},
	{name: "target missing platform", content: `{"targets":{"d":{"device":"x","app":"a"}}}`, shape: true,
		reason: "target platform is required"},
	{name: "retentionDays zero", content: `{"privacy":{"retentionDays":0}}`,
		reason: "value range 1..365"},
	{name: "workers 65", content: `{"resources":{"workers":65}}`,
		reason: "value range 1..64"},
	{name: "workers leading zero", content: `{"resources":{"workers":"04"}}`,
		reason: "string must be canonical (no leading zero)"},
	{name: "worker url not https", content: `{"workers":{"w":{"url":"http://w.example:7443"}}}`,
		reason: "worker url must be https"},
	{name: "secret env name invalid", content: `{"allowedSecretEnv":["1BAD"]}`,
		reason: "env var name pattern"},
	{name: "target app not allowed", content: `{"targets":{"d":{"platform":"android","device":"x","app":"a"}}}`,
		schemaOK: true, reason: "cross-field rule: app must be in allowedApps (Validate, not the schema)"},
	{name: "tizen devtools target", content: `{"allowedApps":["FahisDemo0.demoweb"],"targets":{"tv":{"platform":"tizen","app":"FahisDemo0.demoweb","devtools":"http://127.0.0.1:9222","page":"demo-web"}}}`,
		loadOK: true, schemaOK: true, reason: "a browser DevTools tizen target needs no device"},
	{name: "tizen devtools non-loopback", content: `{"allowedApps":["FahisDemo0.demoweb"],"targets":{"tv":{"platform":"tizen","app":"FahisDemo0.demoweb","devtools":"http://192.168.1.10:9222"}}}`,
		schemaOK: true, reason: "cross-field rule: loopback only (Validate, POLICY_DENIED)"},
	{name: "devtools not a string", content: `{"targets":{"tv":{"platform":"tizen","app":"a","devtools":9222}}}`, shape: true,
		reason: "devtools is a string"},
	{name: "page not a string", content: `{"targets":{"tv":{"platform":"tizen","app":"a","devtools":"http://127.0.0.1:9222","page":1}}}`, shape: true,
		reason: "page is a string"},
	{name: "tizen focusClass and initScript", content: `{"allowedApps":["FahisDemo0.demoweb"],"targets":{"tv":{"platform":"tizen","app":"FahisDemo0.demoweb","devtools":"http://127.0.0.1:9222","focusClass":"focused","initScript":"tizen-stub.js"}}}`,
		loadOK: true, schemaOK: true, reason: "both tizen browser settings"},
	{name: "focusClass not a string", content: `{"targets":{"tv":{"platform":"tizen","app":"a","devtools":"http://127.0.0.1:9222","focusClass":1}}}`, shape: true,
		reason: "focusClass is a string"},
	{name: "tizen devtools target empty page", content: `{"allowedApps":["FahisDemo0.demoweb"],"targets":{"tv":{"platform":"tizen","app":"FahisDemo0.demoweb","devtools":"http://127.0.0.1:9222","page":""}}}`,
		loadOK: true, schemaOK: true, reason: "an empty page is unset, as the loader treats it"},
	{name: "tizen device target empty devtools", content: `{"allowedApps":["FahisDemo0.demoweb"],"targets":{"tv":{"platform":"tizen","app":"FahisDemo0.demoweb","device":"192.168.1.10:26101","devtools":""}}}`,
		loadOK: true, schemaOK: true, reason: "an empty devtools is unset, so a device target stays valid"},
	{name: "devtools uppercase scheme", content: `{"allowedApps":["FahisDemo0.demoweb"],"targets":{"tv":{"platform":"tizen","app":"FahisDemo0.demoweb","devtools":"HTTP://127.0.0.1:9222"}}}`,
		loadOK: true, schemaOK: true, reason: "the URL scheme is case-insensitive (CheckDevTools accepts it)"},
}

func compileConfigSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	raw, err := os.ReadFile(configSchemaPath)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	id := doc.(map[string]any)["$id"].(string)
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	if err := c.AddResource(id, doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile(id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func schemaAccepts(t *testing.T, s *jsonschema.Schema, path string) bool {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("%s: not JSON: %v", path, err)
	}
	return s.Validate(doc) == nil
}

func loadAccepts(t *testing.T, path string) bool {
	t.Helper()
	_, err := Load(Options{
		ExplicitPath: path,
		Env:          envFrom(map[string]string{"FAHIS_HOME": t.TempDir()}),
	})
	return err == nil
}

func TestConfigFixturesMatchLoadAndSchema(t *testing.T) {
	s := compileConfigSchema(t)
	dir := filepath.Join("..", "..", "testdata", "config")

	listed := map[string]bool{}
	for _, c := range configFixtureCases {
		if c.path != "" {
			listed[c.path] = true
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") && !listed[e.Name()] {
			t.Errorf("testdata/config/%s has no row in configFixtureCases", e.Name())
		}
	}

	for _, c := range configFixtureCases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(dir, c.path)
			if c.path == "" {
				path = filepath.Join(t.TempDir(), "fahis.config.json")
				if err := os.WriteFile(path, []byte(c.content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if got := loadAccepts(t, path); got != c.loadOK {
				t.Fatalf("Load accepts = %v, want %v (%s)", got, c.loadOK, c.reason)
			}
			got := schemaAccepts(t, s, path)
			if got != c.schemaOK {
				t.Fatalf("schema accepts = %v, want %v (%s)", got, c.schemaOK, c.reason)
			}
			if c.loadOK && !got {
				t.Fatal("Load accepts this fixture but the schema rejects it")
			}
			if c.shape && got {
				t.Fatal("shape-invalid fixture must be rejected by the schema")
			}
		})
	}
}
