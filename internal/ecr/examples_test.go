package ecr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// exampleArabic are the texts of the Arabic trace, as the native demos show them.
var exampleArabic = []string{"تسجيل الدخول", "مستخدم تجريبي", "اسم المستخدم مطلوب"}

func TestExampleTraces(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "examples", "ecr", "traces", "*.trace.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no example traces: %v", err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			art, err := Compile(decodeFile(t, path), Options{
				Platforms: []string{"android", "ios"},
				AppIOS:    "dev.pinsay.fahis.demo.nativeios",
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := testspec.Parse(art.YAML, art.Name+".fahis.yaml"); err != nil {
				t.Fatalf("the compiled YAML does not validate: %v", err)
			}
			yaml := string(art.YAML)
			if !strings.Contains(yaml, `  match: "ar"`) {
				t.Errorf("match is not ar:\n%s", yaml)
			}
			for _, want := range exampleArabic {
				if !strings.Contains(yaml, want) {
					t.Errorf("the Arabic text %q is not in the YAML", want)
				}
			}
			params, err := os.ReadFile(strings.TrimSuffix(path, ".trace.json") + ".params.json")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(params), "demo-only") {
				t.Fatal("the params file lost its test value")
			}
			if strings.Contains(yaml, "demo-only") || strings.Contains(string(art.MapJSON), "demo-only") {
				t.Error("the secret value is in the compiled YAML or the map")
			}
		})
	}
}

func TestExampleConfigLoads(t *testing.T) {
	for _, dir := range []string{"ecr", "mobile-agent-testers"} {
		t.Run(dir, func(t *testing.T) {
			_, err := config.Load(config.Options{
				ExplicitPath: filepath.Join("..", "..", "examples", dir, "fahis.config.json"),
				WorkDir:      t.TempDir(),
				Env:          func(k string) string { return map[string]string{"FAHIS_HOME": t.TempDir()}[k] },
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
