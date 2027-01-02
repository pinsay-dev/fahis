package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// The --json error envelope goes through the same redaction as the error text on stderr: secret values, emails and
// phone numbers. It stays valid JSON with the same code and exit code.
func TestJSONErrorIsRedacted(t *testing.T) {
	isolateEnv(t)
	const secret = `hunter2-"SECRET"-value`
	t.Setenv("FAHIS_T100_SECRET", secret)
	cfg := writeConfig(t, `{"schemaVersion": 1, "language": "en", "allowedApps": ["com.example.app"],
		"allowedSecretEnv": ["FAHIS_T100_SECRET"]}`)
	for _, c := range []struct{ name, target, want string }{
		{"secret", secret, "[REDACTED]"},
		{"email", "someone@example.com", "[REDACTED]"},
		{"phone", "+966 50 000 0000", "[REDACTED]"},
		{"arabic digits", "٠٥٠ ٠٠٠ ٠٠٠٠", "[REDACTED]"},
		{"nothing to hide", "tv-2026-12-20", "tv-2026-12-20"},
	} {
		t.Run(c.name, func(t *testing.T) {
			args := []string{"--config", cfg, "mcp", "--transport", "http", "--target", c.target}
			var textOut, text bytes.Buffer
			textCode := execute(context.Background(), args, &textOut, &text, deps{})

			var stdout, stderr bytes.Buffer
			code := execute(context.Background(), append([]string{"--json"}, args...), &stdout, &stderr, deps{})
			if code != errcode.ExitInvalidInput || textCode != code {
				t.Fatalf("exit = %d (text %d), want %d; stdout=%s stderr=%s", code, textCode, errcode.ExitInvalidInput, stdout.String(), stderr.String())
			}
			var env jsonErrorEnvelope
			if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
				t.Fatalf("not JSON: %v\n%s", err, stdout.String())
			}
			want := "--target " + c.want + " is not a configured target"
			if env.Error.Code != errcode.InvalidInput || !strings.Contains(env.Error.Message, want) {
				t.Fatalf("envelope = %+v, want the message to contain %q", env, want)
			}
			if got := strings.TrimSpace(text.String()); got != env.Error.Message {
				t.Fatalf("stderr %q differs from the envelope's message %q", got, env.Error.Message)
			}
		})
	}
}

// `fahis ecr compile --json` lists refused traces in its own document, not in the error envelope: same redaction.
func TestECRRefusedMessageIsRedacted(t *testing.T) {
	isolateEnv(t)
	const secret = "hunter2-SECRET-value"
	t.Setenv("FAHIS_T100_SECRET", secret)
	dir := t.TempDir()
	cfg := writeConfig(t, `{"schemaVersion": 1, "language": "en", "allowedApps": ["com.example.app"],
		"allowedSecretEnv": ["FAHIS_T100_SECRET"]}`)
	var stdout, stderr bytes.Buffer
	execute(context.Background(), []string{"--config", cfg, "--json", "ecr", "compile", filepath.Join(dir, secret+".trace.json"),
		"--out", filepath.Join(dir, "out")}, &stdout, &stderr, deps{})
	var doc struct {
		Refused []struct{ Message string }
	}
	if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil || len(doc.Refused) != 1 {
		t.Fatalf("err = %v, stdout = %s, stderr = %s", err, stdout.String(), stderr.String())
	}
	if m := doc.Refused[0].Message; strings.Contains(m, secret) || !strings.Contains(m, "[REDACTED]") {
		t.Fatalf("message = %q", m)
	}
}

// `fahis validate` prints its findings on stdout, as text or JSON: a secret value quoted from the file is hidden in both.
func TestValidateFindingsAreRedacted(t *testing.T) {
	isolateEnv(t)
	const secret = "hunter2-SECRET-value"
	t.Setenv("FAHIS_T100_SECRET", secret)
	dir := t.TempDir()
	cfg := writeConfig(t, `{"schemaVersion": 1, "language": "en", "allowedApps": ["com.example.app"],
		"allowedSecretEnv": ["FAHIS_T100_SECRET"]}`)
	testFile := writeCLIFile(t, dir, "a.fahis.yaml", cliHeader+"status: validated\n"+secret+": 1\n"+cliAssert)
	for _, pre := range [][]string{nil, {"--json"}} {
		var stdout, stderr bytes.Buffer
		code := execute(context.Background(), append(pre, "--config", cfg, "validate", testFile), &stdout, &stderr, deps{})
		if code != errcode.ExitInvalidInput {
			t.Fatalf("%v: exit = %d; stdout=%s stderr=%s", pre, code, stdout.String(), stderr.String())
		}
		if out := stdout.String(); strings.Contains(out, secret) || !strings.Contains(out, "[REDACTED]") {
			t.Errorf("%v: stdout = %s", pre, out)
		}
	}
}
