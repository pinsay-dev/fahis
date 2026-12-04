// Package benchdata holds the JSONL record types shared by the benchmark harness and the report generator.
package benchdata

// Screen is one get_screen measurement.
type Screen struct {
	App, Screen    string
	Iteration      int
	RawFile        string // basename of the raw XML file, "" if none was captured
	RawBytes       int
	DistilledBytes int
	GetScreenMs    float64 // request written -> response read
	Elements       int     // len(data.snapshot.elements) (or the page's element count)
}

// Action is one step of a navigation batch.
type Action struct {
	App, Step string
	Ms        float64
	OK        bool
	ErrorCode string
}

// Process is the per-app process measurement.
type Process struct {
	App          string
	ColdStartMs  float64
	FirstInstall bool
	RSSMedianMiB float64
	RSSMaxMiB    float64
}

// Env describes the host, device and versions of a run.
type Env struct {
	Host, GoVersion, FahisVersion, Device, AndroidRelease, UIA2Version, Tokenizer, TokenizerVersion string
	Apps                                                                                            map[string]string // app -> versionName (versionCode)
}

// Tokens is written by tokens.py.
type Tokens struct {
	File   string
	Tokens int
}

// Record is one JSONL line.
type Record struct {
	Kind    string   `json:"kind"`
	Screen  *Screen  `json:"screen,omitempty"`
	Action  *Action  `json:"action,omitempty"`
	Process *Process `json:"process,omitempty"`
	Env     *Env     `json:"env,omitempty"`
	Tokens  *Tokens  `json:"tokens,omitempty"`
}
