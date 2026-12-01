package cmd

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/spf13/cobra"

	"github.com/cloudwalksolutions/ccloud/internal/app"
	"github.com/cloudwalksolutions/ccloud/internal/cloud"
	"github.com/cloudwalksolutions/ccloud/internal/gateway"
)

func orAllApps(home cloud.Cloud, command *cobra.Command, all func(*cobra.Command, []gateway.App) error) {
	command.Flags().BoolP("all-apps", "A", false, "every app you may read, rather than one")
	one := command.RunE
	command.RunE = func(c *cobra.Command, args []string) error {
		if every, _ := c.Flags().GetBool("all-apps"); !every {
			return one(c, args)
		}
		if named, _ := c.Flags().GetString("app"); named != "" {
			return fmt.Errorf("-A reads every app you may read; leave out --app, or leave out -A to read %s alone", named)
		}
		apps, err := everyApp(c, home)
		if err != nil {
			return err
		}
		return all(c, apps)
	}
}

func everyApp(c *cobra.Command, home cloud.Cloud) ([]gateway.App, error) {
	named, _ := c.Flags().GetString("region")
	regions, err := namedOr(c, home, named, func(*cobra.Command) ([]cloud.Region, error) { return home.Regions, nil })
	if err != nil {
		return nil, err
	}
	done := step(c, "Asking which apps you may read")
	found := make([][]gateway.App, len(regions))
	failed := make([]error, len(regions))
	var asking sync.WaitGroup
	for i, region := range regions {
		asking.Go(func() {
			signedIn, err := sessionOf(c).gateway(c, home, region)
			if err == nil {
				found[i], err = signedIn.Apps(c.Context())
			}
			failed[i] = err
		})
	}
	asking.Wait()
	answered := false
	byName := map[string]*gateway.App{}
	for i, region := range regions {
		if failed[i] != nil {
			skipped(c, region.Name, failed[i])
			continue
		}
		answered = true
		for _, one := range found[i] {
			for j := range one.Environments {
				one.Environments[j].Region = region.Name
			}
			if seen, ok := byName[one.Name]; ok {
				seen.Environments = append(seen.Environments, one.Environments...)
				continue
			}
			byName[one.Name] = &one
		}
	}
	if !answered {
		err := errors.New("no region said which apps you may read")
		done(err, "")
		return nil, err
	}
	apps := make([]gateway.App, 0, len(byName))
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		apps = append(apps, *byName[name])
	}
	done(nil, fmt.Sprintf("You may read %s", quantity(len(apps), "app")))
	return apps, nil
}

func hosting(apps []gateway.App, env string) []gateway.App {
	return slices.DeleteFunc(apps, func(a gateway.App) bool {
		return env != "" && !slices.ContainsFunc(a.Environments, func(e app.Environment) bool { return e.Name == env })
	})
}

func regionsHosting(home cloud.Cloud, a gateway.App, env string) []cloud.Region {
	hosting := app.Environments{All: slices.DeleteFunc(slices.Clone(a.Environments), func(e app.Environment) bool {
		return env != "" && e.Name != env
	})}
	var regions []cloud.Region
	for _, name := range hosting.Regions() {
		region, _ := home.Find(name)
		regions = append(regions, region)
	}
	return regions
}

func noAppHosting(c *cobra.Command, env string) error {
	nothing := "You may read no app in any region."
	if env != "" {
		nothing = fmt.Sprintf("No app you may read has a %s environment.", env)
	}
	_, err := fmt.Fprintln(c.OutOrStdout(), nothing)
	return err
}

const readingAtOnce = 8

type appRead[T any] struct {
	app   gateway.App
	found T
}

func eachApp[T any](c *cobra.Command, doing string, apps []gateway.App, read func(gateway.App) (T, error)) []appRead[T] {
	done := step(c, doing)
	found := make([]T, len(apps))
	failed := make([]error, len(apps))
	turns := make(chan struct{}, readingAtOnce)
	var reading sync.WaitGroup
	for i, a := range apps {
		reading.Go(func() {
			turns <- struct{}{}
			defer func() { <-turns }()
			found[i], failed[i] = read(a)
		})
	}
	reading.Wait()
	done(nil, doing)
	var results []appRead[T]
	for i, a := range apps {
		if failed[i] != nil {
			skipped(c, a.Name, failed[i])
			continue
		}
		results = append(results, appRead[T]{app: a, found: found[i]})
	}
	return results
}

func skipped(c *cobra.Command, what string, why error) {
	fmt.Fprintf(c.ErrOrStderr(), "Skipped %s: %v\n", what, why)
}
