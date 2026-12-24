package ecr

import (
	"fmt"
	"io"
	"strings"
)

// WriteLines prints a replay result in the lines `ecr replay` prints, which mobile-agent-testers reads back. A
// failure goes to stderr, everything else to stdout. bugIDs are the oracles the trace records as bugs.
func WriteLines(stdout, stderr io.Writer, traceID, outcome string, r ReplayResult, bugIDs []string) {
	head := func(label string) string {
		return fmt.Sprintf("%-5s %s (fahis, %d ms)", label, traceID, r.DurationMs)
	}
	switch outcome {
	case OutcomePass:
		_, _ = fmt.Fprintln(stdout, head("pass"))
		for _, w := range r.Warnings {
			_, _ = fmt.Fprintf(stdout, "      warning: %s\n", w)
		}
	case OutcomeKnownBug:
		_, _ = fmt.Fprintln(stdout, head("bug"))
		for _, d := range r.Divergences {
			_, _ = fmt.Fprintln(stdout, "      "+describe(d))
		}
		_, _ = fmt.Fprintln(stdout, "      This oracle was recorded as a bug, and the bug is still there. The steps after it did not run.")
	case OutcomeFixed:
		_, _ = fmt.Fprintln(stdout, head("fixed"))
		_, _ = fmt.Fprintf(stdout, "      Recorded as a bug, and it holds now: %s. Remove \"observed\": \"failed\" from the trace to keep it as a guard.\n", strings.Join(bugIDs, ", "))
		for _, w := range r.Warnings {
			_, _ = fmt.Fprintf(stdout, "      warning: %s\n", w)
		}
	default:
		_, _ = fmt.Fprintln(stderr, head("FAIL"))
		oracle := false
		for _, d := range r.Divergences {
			_, _ = fmt.Fprintln(stderr, "      "+describe(d))
			oracle = oracle || d.Type == "oracle_failed"
		}
		if oracle {
			_, _ = fmt.Fprintln(stderr, "      A failed oracle is never repaired: it is a regression or an intended change, and a person decides.")
		}
	}
}

func describe(d Divergence) string {
	s := d.Type
	if d.StepID != "" {
		s += "  step " + d.StepID
	}
	if d.Type == "oracle_failed" && d.OracleID != "" {
		s += "  oracle " + d.OracleID
	}
	if d.Message != "" {
		s += ": " + d.Message
	}
	return s
}
