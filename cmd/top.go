package cmd

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/cloudwalksolutions/ccloud/internal/app"
	"github.com/cloudwalksolutions/ccloud/internal/cloud"
	"github.com/cloudwalksolutions/ccloud/internal/gateway"
)

type regionUsage struct {
	region cloud.Region
	usage  app.Usage
}

func topCmd(home cloud.Cloud) *cobra.Command {
	var app, region, env string
	var verbose bool
	command := &cobra.Command{
		Use:     "top [-e <env>] [--app <app>]",
		Short:   "How much CPU and memory an app uses, everywhere or in one environment, and what is under pressure",
		Example: "  ccloud top\n  ccloud top -e prod",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			named, err := whichApp(c, home, app)
			if err != nil {
				return err
			}
			usages, err := usagesOf(c, home, region, named, env)
			if err != nil {
				return err
			}
			if len(usages) == 0 {
				_, err := fmt.Fprintf(c.OutOrStdout(), "%s has no environment you may read.\n", named)
				return err
			}
			return printTree(c.OutOrStdout(), named, usages, verbose)
		},
	}
	command.Flags().BoolVarP(&verbose, "verbose", "v", false, "each workload's containers too, with the node each runs on")
	appFlag(command, &app)
	orAllApps(home, command, func(c *cobra.Command, apps []gateway.App) error { return topAll(c, home, apps, env) })
	command.PreRunE = func(c *cobra.Command, _ []string) error {
		if every, _ := c.Flags().GetBool("all-apps"); every && verbose {
			return errors.New("-A shows each app's environments, not its containers; ccloud top -a <app> -v shows one app's")
		}
		return nil
	}
	command.Flags().StringVarP(&region, "region", "r", "", regionHelp(home)+"; every region hosting the app when left out")
	command.Flags().StringVarP(&env, "env", "e", "", "one environment; every environment when left out")
	return command
}

func topAll(c *cobra.Command, home cloud.Cloud, apps []gateway.App, env string) error {
	apps = hosting(apps, env)
	if len(apps) == 0 {
		return noAppHosting(c, env)
	}
	used := eachApp(c, "Asking what each app uses", apps, func(a gateway.App) ([]regionUsage, error) {
		return askUsages(c, home, regionsHosting(home, a, env), a.Name, env)
	})
	return printAppsTree(c.OutOrStdout(), used)
}

func usagesOf(c *cobra.Command, home cloud.Cloud, name, named, env string) (usages []regionUsage, err error) {
	regions, err := namedOr(c, home, name, func(*cobra.Command) ([]cloud.Region, error) { return home.Regions, nil })
	if err != nil {
		return nil, err
	}
	names := make([]string, len(regions))
	for i, region := range regions {
		names[i] = region.Name
	}
	done := step(c, fmt.Sprintf("Asking %s what %s uses", app.And(names), named))
	defer func() { done(err, fmt.Sprintf("Read what %s uses", named)) }()
	return askUsages(c, home, regions, named, env)
}

func askUsages(c *cobra.Command, home cloud.Cloud, regions []cloud.Region, named, env string) (usages []regionUsage, err error) {
	for _, region := range regions {
		signedIn, err := sessionOf(c).gateway(c, home, region)
		var found []app.Usage
		if err == nil {
			found, err = signedIn.Resources(c.Context(), named, env)
		}
		if err != nil {
			return nil, fmt.Errorf("asking %s what %s uses: %w", region.Name, named, err)
		}
		for _, usage := range found {
			usages = append(usages, regionUsage{region: region, usage: usage})
		}
	}
	return usages, nil
}
