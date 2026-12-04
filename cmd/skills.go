package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/cloudwalksolutions/ccloud/internal/skills"
)

func skillsCmd() *cobra.Command {
	command := &cobra.Command{
		Use:   "skills",
		Short: "Skills that teach your coding agent to diagnose your app and prove a change works live",
	}
	command.AddCommand(&cobra.Command{
		Use:     "install",
		Short:   "Install ccloud's skills for Claude Code into ~/.claude/skills, replacing older copies",
		Example: "  ccloud skills install",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			installed, err := skills.Install(filepath.Join(home, ".claude", "skills"))
			for _, dir := range installed {
				fmt.Fprintln(c.OutOrStdout(), dir)
			}
			return err
		},
	})
	return command
}
