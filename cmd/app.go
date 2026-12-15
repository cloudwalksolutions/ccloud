package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/cloudwalksolutions/ccloud/internal/app"
	"github.com/cloudwalksolutions/ccloud/internal/cloud"
	"github.com/cloudwalksolutions/ccloud/internal/repo"
)

type envOf func(*cobra.Command) (string, error)

func ciEnv(*cobra.Command) (string, error) { return "ci", nil }

const envHelp = "the environment: prod, stage, ci, or a feature environment's name"

func appFlag(command *cobra.Command, app *string) {
	command.Flags().StringVarP(app, "app", "a", "", "the app, as it is named in its namespaces")
}

func regionHelp(home cloud.Cloud) string {
	return "the " + home.Name + " region: " + strings.Join(home.Names(), ", ")
}

func appCmd(home cloud.Cloud, command *cobra.Command, env envOf, run func(*cobra.Command, cloud.Region, string) error) *cobra.Command {
	var app, region string
	appFlag(command, &app)
	command.Flags().StringVarP(&region, "region", "r", "", regionHelp(home)+"; found for you when left out")
	if command.Args == nil {
		command.Args = cobra.NoArgs
	}
	command.RunE = func(c *cobra.Command, _ []string) error {
		named, err := whichApp(c, home, app)
		if err != nil {
			return err
		}
		environment, err := env(c)
		if err != nil {
			return err
		}
		found, err := regionFor(c, home, region, named, environment)
		if err != nil {
			return err
		}
		return run(c, found, named)
	}
	return command
}

func whichApp(c *cobra.Command, home cloud.Cloud, app string) (string, error) {
	named, err := appNamed(home, app)
	if err == nil && named == "" {
		err = fmt.Errorf("which app? %s --app <app>", c.CommandPath())
	}
	return named, err
}

func appNamed(home cloud.Cloud, app string) (string, error) {
	if app != "" {
		return app, nil
	}
	wd, _ := os.Getwd()
	_, named, err := repo.App(wd, home.AppDir())
	return named, err
}

func regionFor(c *cobra.Command, home cloud.Cloud, name, app, env string) (cloud.Region, error) {
	if name != "" {
		return home.Find(name)
	}
	environments, err := everyRegionsEnvironments(c, home, app)
	if err != nil {
		return cloud.Region{}, err
	}
	environment, err := environments.Named(env)
	if err != nil {
		return cloud.Region{}, err
	}
	return home.Find(environment.Region)
}

func environmentsIn(c *cobra.Command, home cloud.Cloud, region cloud.Region, named string) (app.Environments, error) {
	found, err := sessionOf(c).environmentsOf(c, home, region, named)
	for i := range found {
		found[i].Region = region.Name
	}
	return app.Environments{App: named, All: found}, err
}

func findNamespace(home cloud.Cloud, run func(c *cobra.Command, region cloud.Region, named, env, namespace string) error) func(*cobra.Command, cloud.Region, string) error {
	return func(c *cobra.Command, region cloud.Region, named string) error {
		env, _ := c.Flags().GetString("env")
		environments, err := environmentsIn(c, home, region, named)
		if err != nil {
			return err
		}
		environment, err := environments.Named(env)
		if err != nil {
			return err
		}
		return run(c, region, named, env, environment.Namespace)
	}
}

func everyRegionsEnvironments(c *cobra.Command, home cloud.Cloud, named string) (app.Environments, error) {
	environments := app.Environments{App: named}
	done := step(c, fmt.Sprintf("Finding where %s runs in %s", named, app.And(home.Names())))
	found := make([][]app.Environment, len(home.Regions))
	failed := make([]error, len(home.Regions))
	var asking sync.WaitGroup
	for i, region := range home.Regions {
		asking.Go(func() {
			found[i], failed[i] = sessionOf(c).environmentsOf(c, home, region, named)
		})
	}
	asking.Wait()
	var unanswered []error
	for i, region := range home.Regions {
		if err := failed[i]; err != nil {
			unanswered = append(unanswered, fmt.Errorf("asking %s where %s runs: %w", region.Name, named, err))
			continue
		}
		for _, environment := range found[i] {
			environment.Region = region.Name
			environments.All = append(environments.All, environment)
		}
	}
	if len(unanswered) > 0 {
		err := fmt.Errorf("%w; or name the region with --region", errors.Join(unanswered...))
		done(err, "")
		return environments, err
	}
	if len(environments.All) == 0 {
		err := fmt.Errorf("no region runs %s, or you may not read any of its environments", named)
		done(err, "")
		return environments, err
	}
	done(nil, fmt.Sprintf("%s runs in %s", named, app.And(environments.Regions())))
	return environments, nil
}
