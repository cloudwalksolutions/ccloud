package cmd

import (
	"context"
	"fmt"
	"io"
	"slices"

	"github.com/spf13/cobra"

	"github.com/cloudwalksolutions/ccloud/internal/cloud"
)

func Run(args []string, stdout, stderr io.Writer, home cloud.Cloud, version string) error {
	return RunContext(context.Background(), args, stdout, stderr, home, version)
}

func RunContext(ctx context.Context, args []string, stdout, stderr io.Writer, home cloud.Cloud, version string) error {
	root := &cobra.Command{
		Use:           "ccloud",
		Version:       version,
		Short:         fmt.Sprintf("The developer CLI for your apps in the %s cloud", home.Name),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	running, checks := checkedRelease(home, version)
	asksVersion := slices.Contains(args, "--version") || slices.Contains(args, "-v")
	if asksVersion && checks {
		root.SetVersionTemplate("ccloud version {{.Version}}\n" + newerRelease(home, running))
	}
	root.AddCommand(authCmd(home), clustersCmd(home), workflowCmd(home), logsCmd(home), topCmd(home), netCmd(home), appInfoCmd(home), dbCmd(home), secretsCmd(home), skillsCmd())
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	err := root.ExecuteContext(withSession(ctx))
	if !asksVersion && checks && dueForUpdateCheck() {
		fmt.Fprint(stderr, newerRelease(home, running))
	}
	return err
}
