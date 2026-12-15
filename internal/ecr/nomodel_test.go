package ecr

import (
	"os"
	"strings"
	"testing"
)

// Fahis replays a trace without a model: go.mod requires no module of an AI provider or framework.
func TestGoModRequiresNoModelClient(t *testing.T) {
	data, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	inBlock := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "require (":
			inBlock = true
		case line == ")":
			inBlock = false
		case strings.HasPrefix(line, "require "):
			paths = append(paths, strings.Fields(strings.TrimPrefix(line, "require "))[0])
		case inBlock && line != "" && !strings.HasPrefix(line, "//"):
			paths = append(paths, strings.Fields(line)[0])
		}
	}
	if len(paths) == 0 {
		t.Fatal("no required modules found in go.mod")
	}
	for _, p := range paths {
		for _, bad := range []string{"anthropic", "openai", "genai", "generativeai", "langchain", "cohere", "mistral", "ollama"} {
			if strings.Contains(strings.ToLower(p), bad) {
				t.Errorf("go.mod requires %s (contains %q)", p, bad)
			}
		}
	}
}
