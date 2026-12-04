package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func (a *app) newCompletionCmd() *cobra.Command {
	return &cobra.Command{
		Use:       "completion SHELL",
		Short:     "Generate shell completion script (bash, zsh, fish, powershell)",
		Args:      cobra.ExactArgs(1),
		ValidArgs: []string{"bash", "zsh", "fish", "powershell"},
		RunE: func(cmd *cobra.Command, args []string) error {
			root := cmd.Root()
			switch args[0] {
			case "bash":
				return root.GenBashCompletionV2(a.stdout, true)
			case "zsh":
				return root.GenZshCompletion(a.stdout)
			case "fish":
				return root.GenFishCompletion(a.stdout, true)
			case "powershell":
				return root.GenPowerShellCompletionWithDesc(a.stdout)
			default:
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("unsupported shell %q (supported: bash, zsh, fish, powershell)", args[0]))
			}
		},
	}
}
