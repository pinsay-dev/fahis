package cli

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/docs"
	"github.com/pinsay-dev/fahis/internal/i18n"
)

// newDocsCmd prints the embedded docs and skills. The language is the CLI's own (the persistent --lang flag,
// the config, otherwise ar), so no local --lang flag is declared.
func (a *app) newDocsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "docs [topic]",
		Short: "Print Fahis docs and agent skills (YAML tests, MCP, Arabic, planner/generator/healer)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			lang := string(a.lang)
			if len(args) == 1 {
				text, err := docs.Get(fahis.Docs, args[0], lang)
				if err != nil {
					return err
				}
				_, err = fmt.Fprint(a.stdout, docs.Body(text))
				return err
			}
			topics, err := docs.List(fahis.Docs, lang)
			if err != nil {
				return err
			}
			width := 0
			for _, t := range topics {
				width = max(width, utf8.RuneCountInString(t.Name))
			}
			for _, t := range topics {
				pad := strings.Repeat(" ", width-utf8.RuneCountInString(t.Name)+2)
				if _, err := fmt.Fprintf(a.stdout, "%s%s%s\n", t.Name, pad, t.Title); err != nil {
					return err
				}
			}
			_, err = fmt.Fprintf(a.stdout, "\n%s\n", i18n.T(a.lang, "docs.list.footer"))
			return err
		},
	}
}
