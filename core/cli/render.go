package cli

import (
	"bytes"
	"fmt"
	"os"

	"core/templates"

	"github.com/spf13/cobra"
)

// The production base URL the published plugin's skill points at.
const productionBaseURL = "https://extroverted.airstate.dev"

var renderCheck bool

var renderSkillCmd = &cobra.Command{
	Use:   "render-skill <path>",
	Short: "Write the production SKILL.md for the Claude Code plugin (--check: fail if it differs)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		out, err := templates.Render("skill.md.tmpl", templates.For(productionBaseURL, ""))
		if err != nil {
			return err
		}
		if renderCheck {
			current, err := os.ReadFile(args[0])
			if err != nil || !bytes.Equal(current, []byte(out)) {
				return fmt.Errorf("%s is out of date; run: go run . render-skill %s", args[0], args[0])
			}
			return nil
		}
		return os.WriteFile(args[0], []byte(out), 0o644)
	},
}

func init() {
	renderSkillCmd.Flags().BoolVar(&renderCheck, "check", false, "fail if the file differs instead of writing it")
	rootCmd.AddCommand(renderSkillCmd)
}
