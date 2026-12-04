package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"time"
)

// mcpClient speaks newline-delimited JSON-RPC 2.0 to a `fahis mcp` process on stdio.
type mcpClient struct {
	in     io.Writer
	out    *bufio.Reader
	nextID int
}

func newMCPClient(in io.Writer, out io.Reader) *mcpClient {
	return &mcpClient{in: in, out: bufio.NewReaderSize(out, 1<<20), nextID: 1}
}

func (c *mcpClient) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = c.in.Write(append(b, '\n'))
	return err
}

// readResponse reads lines until the response with the given id.
func (c *mcpClient) readResponse(id int) (json.RawMessage, error) {
	for {
		line, err := c.out.ReadBytes('\n')
		if len(line) > 0 {
			var m struct {
				ID     *int            `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  *struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if jerr := json.Unmarshal(line, &m); jerr != nil {
				return nil, fmt.Errorf("stdout line is not JSON: %q", line)
			}
			if m.ID != nil && *m.ID == id {
				if m.Error != nil {
					return nil, fmt.Errorf("json-rpc error %d: %s", m.Error.Code, m.Error.Message)
				}
				return m.Result, nil
			}
		}
		if err != nil {
			return nil, fmt.Errorf("reading response %d: %w", id, err)
		}
	}
}

func (c *mcpClient) initialize() error {
	id := c.nextID
	c.nextID++
	if err := c.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": "initialize", "params": map[string]any{
		"protocolVersion": "2025-11-25", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "fahis-bench", "version": "0"},
	}}); err != nil {
		return err
	}
	if _, err := c.readResponse(id); err != nil {
		return err
	}
	return c.send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
}

// toolResult is a tools/call outcome: the structured envelope bytes as received.
type toolResult struct {
	Raw     []byte // the result JSON bytes as received
	OK      bool
	Data    json.RawMessage
	ErrCode string
	Elapsed time.Duration
}

// call runs tools/call and measures request written -> response read.
func (c *mcpClient) call(name string, args map[string]any) (*toolResult, error) {
	id := c.nextID
	c.nextID++
	start := time.Now()
	if err := c.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args}}); err != nil {
		return nil, err
	}
	res, err := c.readResponse(id)
	elapsed := time.Since(start)
	if err != nil {
		return nil, err
	}
	var r struct {
		StructuredContent struct {
			OK    bool            `json:"ok"`
			Data  json.RawMessage `json:"data"`
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		} `json:"structuredContent"`
	}
	if err := json.Unmarshal(res, &r); err != nil {
		return nil, fmt.Errorf("%s: result is not JSON: %w", name, err)
	}
	return &toolResult{Raw: []byte(res), OK: r.StructuredContent.OK, Data: r.StructuredContent.Data,
		ErrCode: r.StructuredContent.Error.Code, Elapsed: elapsed}, nil
}
