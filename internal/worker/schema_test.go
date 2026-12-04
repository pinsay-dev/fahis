package worker

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func compileSchema(t *testing.T, file string) *jsonschema.Schema {
	t.Helper()
	path := filepath.Join("..", "..", "schemas", "worker", file)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(file, doc); err != nil {
		t.Fatal(err)
	}
	sch, err := c.Compile(file)
	if err != nil {
		t.Fatalf("%s does not compile: %v", file, err)
	}
	return sch
}

func validate(t *testing.T, sch *jsonschema.Schema, raw []byte) error {
	t.Helper()
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("not JSON: %s", raw)
	}
	return sch.Validate(doc)
}

const goodPolicy = `{"schemaVersion":1,"clients":[{"commonName":"ctl-a","sha256":"` +
	"0000000000000000000000000000000000000000000000000000000000000000" + `"}],
"devices":[{"id":"emulator-5580","platform":"android"}],"allowedApps":["dev.pinsay.fahis.demo"],
"allowedSecretEnv":["FAHIS_TEST_PW"],"operations":["get_screen","execute_batch"],"maxSessions":2,
"maxArtifactBytes":1048576,"maxDeadlineMs":60000,"screenshots":"masked","video":false,
"sensitiveIds":["app:id/pass"],"sensitiveLabels":["Password"]}`

func TestPolicySchema(t *testing.T) {
	sch := compileSchema(t, "policy.v1.schema.json")
	if err := validate(t, sch, []byte(goodPolicy)); err != nil {
		t.Fatalf("good policy rejected by the schema: %v", err)
	}
	if _, err := ParsePolicy([]byte(goodPolicy)); err != nil {
		t.Fatalf("good policy rejected by ParsePolicy: %v", err)
	}
	// One bad policy per rule: the schema and ParsePolicy must both refuse each.
	mut := func(f func(m map[string]any)) []byte {
		var m map[string]any
		_ = json.Unmarshal([]byte(goodPolicy), &m)
		f(m)
		b, _ := json.Marshal(m)
		return b
	}
	bad := map[string][]byte{
		"schemaVersion 2":        mut(func(m map[string]any) { m["schemaVersion"] = 2 }),
		"no clients":             mut(func(m map[string]any) { m["clients"] = []any{} }),
		"empty commonName":       mut(func(m map[string]any) { m["clients"] = []any{map[string]any{"commonName": ""}} }),
		"uppercase sha256":       mut(func(m map[string]any) { m["clients"] = []any{map[string]any{"commonName": "a", "sha256": "ABC"}} }),
		"no devices":             mut(func(m map[string]any) { m["devices"] = []any{} }),
		"unknown platform":       mut(func(m map[string]any) { m["devices"] = []any{map[string]any{"id": "d", "platform": "symbian"}} }),
		"no allowedApps":         mut(func(m map[string]any) { m["allowedApps"] = []any{} }),
		"bad secret env name":    mut(func(m map[string]any) { m["allowedSecretEnv"] = []any{"1BAD"} }),
		"unknown operation":      mut(func(m map[string]any) { m["operations"] = []any{"save_test"} }),
		"no operations":          mut(func(m map[string]any) { m["operations"] = []any{} }),
		"maxSessions 5":          mut(func(m map[string]any) { m["maxSessions"] = 5 }),
		"maxArtifactBytes 3 GiB": mut(func(m map[string]any) { m["maxArtifactBytes"] = int64(3) << 30 }),
		"maxDeadlineMs 999":      mut(func(m map[string]any) { m["maxDeadlineMs"] = 999 }),
		"screenshots maybe":      mut(func(m map[string]any) { m["screenshots"] = "maybe" }),
		"video true":             mut(func(m map[string]any) { m["video"] = true }),
		"unknown member":         mut(func(m map[string]any) { m["extra"] = 1 }),
		"empty sensitive id":     mut(func(m map[string]any) { m["sensitiveIds"] = []any{""} }),
	}
	for name, raw := range bad {
		if err := validate(t, sch, raw); err == nil {
			t.Errorf("%s: the schema accepted it", name)
		}
		if _, err := ParsePolicy(raw); err == nil {
			t.Errorf("%s: ParsePolicy accepted it", name)
		}
	}
}

func TestWorkerSchemasAgainstServer(t *testing.T) {
	e := newEnv(t, nil)
	c := e.client("ctl-a")
	check := func(file string, raw []byte) {
		t.Helper()
		if err := validate(t, compileSchema(t, file), raw); err != nil {
			t.Errorf("%s rejects %s: %v", file, raw, err)
		}
	}
	data := func(env Envelope) []byte { return env.Data }

	_, env := e.do(c, "GET", "/v1/info", nil)
	check("info.response.json", data(env))
	_, env = e.do(c, "GET", "/v1/devices", nil)
	check("devices.response.json", data(env))

	create := e.createReq()
	check("create.request.json", mustJSON(create))
	st, env := e.do(c, "POST", "/v1/sessions", create)
	if st != 200 {
		t.Fatalf("create: %d", st)
	}
	var d struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(env.Data, &d)

	cmd := CommandRequest{RequestID: "schema-1", Deadline: e.deadline(time.Minute),
		Command: Command{Tool: "get_screen", Args: json.RawMessage(`{}`)}}
	check("command.request.json", mustJSON(cmd))
	if st, _ := e.do(c, "POST", "/v1/sessions/"+d.SessionID+"/commands", cmd); st != 200 {
		t.Fatalf("command: %d", st)
	}
	_, env = e.do(c, "POST", "/v1/sessions/"+d.SessionID+"/heartbeat", nil)
	check("heartbeat.response.json", data(env))

	apk := testAPK(t, demoApp)
	_, env = e.put(c, sumHex(apk), apk)
	check("upload.response.json", data(env))

	// The schemas also refuse what the server refuses.
	badCmd := CommandRequest{RequestID: "x", Deadline: cmd.Deadline, Command: Command{Tool: "save_test", Args: json.RawMessage(`{}`)}}
	if validate(t, compileSchema(t, "command.request.json"), mustJSON(badCmd)) == nil {
		t.Error("command.request.json accepted save_test")
	}
	withSession := cmd
	withSession.Command.Args = json.RawMessage(`{"sessionId":"s"}`)
	if validate(t, compileSchema(t, "command.request.json"), mustJSON(withSession)) == nil {
		t.Error("command.request.json accepted args with sessionId")
	}
}
