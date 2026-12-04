package cmd

import (
	"errors"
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
		Short:   "Install ccloud's skills for Claude Code (~/.claude/skills) and pi (~/.agents/skills), replacing older copies",
		Example: "  ccloud skills install",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			found := false
			for _, agent := range codingAgents {
				if _, err := os.Stat(filepath.Join(home, agent.home)); err != nil {
					continue
				}
				found = true
				installed, err := skills.Install(filepath.Join(home, agent.skills))
				for _, dir := range installed {
					fmt.Fprintln(c.OutOrStdout(), dir)
				}
				if err != nil {
					return err
				}
			}
			if !found {
				return errors.New("found no coding agent to give skills to: neither ~/.claude nor ~/.pi exists")
			}
			return nil
		},
	})
	return command
}

var codingAgents = []struct{ home, skills string }{
	{home: ".claude", skills: filepath.Join(".claude", "skills")},
	{home: ".pi", skills: filepath.Join(".agents", "skills")},
}
