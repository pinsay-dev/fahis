// Package schema generates the MCP JSON Schemas (SPEC §10) from the normative copies of SPEC §10.1-10.3 in spec/.
package schema

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed spec/*.json
var specFS embed.FS

const (
	draft   = "https://json-schema.org/draft/2020-12/schema"
	baseURL = "https://fahis.pinsay.dev/schemas/"
)

// Tool is one MCP tool's generated schemas.
type Tool struct {
	Name   string
	Input  json.RawMessage // complete schema: $schema, $id, specialized $defs, and the input object
	Output json.RawMessage // $schema, $id, $defs, and oneOf [success envelope (data = tool output), failure envelope]
}

func load(name string) (any, error) {
	b, err := specFS.ReadFile("spec/" + name)
	if err != nil {
		return nil, err
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("schema: spec/%s: %w", name, err)
	}
	return v, nil
}

func loadObject(name string) (map[string]any, error) {
	v, err := load(name)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("schema: spec/%s is not an object", name)
	}
	return m, nil
}

// specializedDefs returns a fresh specialized $defs map.
func specializedDefs() (map[string]any, error) {
	d, err := loadObject("defs.json")
	if err != nil {
		return nil, err
	}
	defs, ok := d["$defs"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("schema: spec/defs.json has no $defs")
	}
	if err := specialize(defs); err != nil {
		return nil, err
	}
	return defs, nil
}

func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Defs returns the specialized {"$defs":{...}}.
func Defs() (json.RawMessage, error) {
	defs, err := specializedDefs()
	if err != nil {
		return nil, err
	}
	return marshal(map[string]any{"$defs": defs})
}

type rawTool struct {
	Name   string         `json:"name"`
	Input  map[string]any `json:"input"`
	Output map[string]any `json:"output"`
}

var (
	toolsOnce sync.Once
	toolsVal  []Tool
	toolsErr  error
)

// Tools returns the 11 tools of SPEC §10.3 in order, with deterministic bytes.
func Tools() ([]Tool, error) {
	toolsOnce.Do(func() { toolsVal, toolsErr = buildTools() })
	if toolsErr != nil {
		return nil, toolsErr
	}
	return append([]Tool(nil), toolsVal...), nil
}

func buildTools() ([]Tool, error) {
	b, err := specFS.ReadFile("spec/tools.json")
	if err != nil {
		return nil, err
	}
	var raws []rawTool
	if err := json.Unmarshal(b, &raws); err != nil {
		return nil, fmt.Errorf("schema: spec/tools.json: %w", err)
	}
	var tools []Tool
	for _, r := range raws {
		defs, err := specializedDefs()
		if err != nil {
			return nil, err
		}
		in := r.Input
		in["$schema"] = draft
		in["$id"] = baseURL + "mcp/" + r.Name + ".input.json"
		in["$defs"] = defs

		okEnv, err := loadObject("envelope_ok.json")
		if err != nil {
			return nil, err
		}
		okEnv["properties"].(map[string]any)["data"] = r.Output
		errEnv, err := loadObject("envelope_error.json")
		if err != nil {
			return nil, err
		}
		out := map[string]any{
			"$schema": draft,
			"$id":     baseURL + "mcp/" + r.Name + ".output.json",
			"$defs":   defs,
			"oneOf":   []any{okEnv, errEnv},
		}
		inB, err := marshal(in)
		if err != nil {
			return nil, err
		}
		outB, err := marshal(out)
		if err != nil {
			return nil, err
		}
		tools = append(tools, Tool{Name: r.Name, Input: inB, Output: outB})
	}
	return tools, nil
}

// Generate returns every generated file: path relative to schemas/ -> bytes.
func Generate() (map[string][]byte, error) {
	files := map[string][]byte{}
	defs, err := specializedDefs()
	if err != nil {
		return nil, err
	}
	b, err := marshal(map[string]any{"$schema": draft, "$id": baseURL + "mcp/defs.json", "$defs": defs})
	if err != nil {
		return nil, err
	}
	files["mcp/defs.json"] = b

	snapDefs, err := specializedDefs()
	if err != nil {
		return nil, err
	}
	b, err = marshal(map[string]any{
		"$schema": draft, "$id": baseURL + "snapshot.v1.schema.json",
		"$defs": snapDefs, "$ref": "#/$defs/Snapshot",
	})
	if err != nil {
		return nil, err
	}
	files["snapshot.v1.schema.json"] = b

	tools, err := Tools()
	if err != nil {
		return nil, err
	}
	for _, t := range tools {
		files["mcp/"+t.Name+".input.json"] = t.Input
		files["mcp/"+t.Name+".output.json"] = t.Output
	}
	return files, nil
}

var (
	compileMu sync.Mutex
	compiled  = map[string]*jsonschema.Schema{}
)

type noLoader struct{}

func (noLoader) Load(url string) (any, error) {
	return nil, fmt.Errorf("schema: network and file loading is disabled (%s)", url)
}

// compileDoc compiles one schema document held in memory, with no loader for anything else.
func compileDoc(raw []byte) (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	id := doc.(map[string]any)["$id"].(string)
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.UseLoader(noLoader{})
	if err := c.AddResource(id, doc); err != nil {
		return nil, err
	}
	return c.Compile(id)
}

func compileTool(tool string, output bool) (*jsonschema.Schema, error) {
	key := tool + ".input"
	if output {
		key = tool + ".output"
	}
	compileMu.Lock()
	defer compileMu.Unlock()
	if s, ok := compiled[key]; ok {
		return s, nil
	}
	tools, err := Tools()
	if err != nil {
		return nil, err
	}
	for _, t := range tools {
		if t.Name != tool {
			continue
		}
		raw := t.Input
		if output {
			raw = t.Output
		}
		s, err := compileDoc(raw)
		if err != nil {
			return nil, err
		}
		compiled[key] = s
		return s, nil
	}
	return nil, fmt.Errorf("schema: unknown tool %q", tool)
}

// CompileInput returns the compiled input schema of tool (cached).
func CompileInput(tool string) (*jsonschema.Schema, error) { return compileTool(tool, false) }

// CompileOutput returns the compiled output schema of tool (cached).
func CompileOutput(tool string) (*jsonschema.Schema, error) { return compileTool(tool, true) }
