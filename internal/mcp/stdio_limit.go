package mcp

import (
	"bufio"
	"encoding/json"
	"io"
	"sync"

	gomcp "github.com/mark3labs/mcp-go/mcp"
)

// syncWriter serialises writes so the limiter's own error lines never interleave with mcp-go's responses.
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

// lineLimiter hands mcp-go's stdio reader one newline-terminated message at a time and refuses a message longer
// than maxRequestBytes: it discards the rest of that line, answers JSON-RPC -32600 "request exceeds 1 MiB"
// (null id, the id cannot be trusted) on out, and keeps serving the next line.
type lineLimiter struct {
	r       *bufio.Reader
	out     io.Writer
	pending []byte
	err     error
}

func newLineLimiter(in io.Reader, out io.Writer) *lineLimiter {
	return &lineLimiter{r: bufio.NewReaderSize(in, 64*1024), out: out}
}

func (l *lineLimiter) Read(p []byte) (int, error) {
	if len(l.pending) == 0 {
		if l.err != nil {
			return 0, l.err
		}
		l.pending, l.err = l.nextLine()
		if len(l.pending) == 0 {
			return 0, l.err
		}
	}
	n := copy(p, l.pending)
	l.pending = l.pending[n:]
	return n, nil
}

// nextLine returns the next line within the bound, with its newline. At the end of input it returns what is
// left together with the error.
func (l *lineLimiter) nextLine() ([]byte, error) {
	var line []byte
	oversize := false
	for {
		chunk, err := l.r.ReadSlice('\n')
		if !oversize {
			line = append(line, chunk...)
			content := len(line)
			if content > 0 && line[content-1] == '\n' {
				content--
			}
			if content > maxRequestBytes {
				oversize, line = true, nil
			}
		}
		switch err {
		case nil:
			if oversize {
				l.refuse()
				oversize = false
				continue
			}
			return line, nil
		case bufio.ErrBufferFull:
			continue
		default:
			if oversize {
				l.refuse()
				return nil, err
			}
			return line, err
		}
	}
}

func (l *lineLimiter) refuse() {
	b, _ := json.Marshal(struct {
		JSONRPC string `json:"jsonrpc"`
		ID      any    `json:"id"`
		Error   any    `json:"error"`
	}{"2.0", nil, struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}{gomcp.INVALID_REQUEST, "request exceeds 1 MiB"}})
	_, _ = l.out.Write(append(b, '\n'))
}
