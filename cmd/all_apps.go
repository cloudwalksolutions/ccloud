package cmd

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/spf13/cobra"

	"github.com/cloudwalksolutions/ccloud/internal/cloud"
	"github.com/cloudwalksolutions/ccloud/internal/gateway"
)

func orAllApps(command *cobra.Command, all func(*cobra.Command) error) {
	command.Flags().BoolP("all-apps", "A", false, "every app you may read, rather than one")
	command.MarkFlagsMutuallyExclusive("all-apps", "app")
	one := command.RunE
	command.RunE = func(c *cobra.Command, args []string) error {
		if every, _ := c.Flags().GetBool("all-apps"); every {
			return all(c)
		}
		return one(c, args)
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

func skipped(c *cobra.Command, what string, why error) {
	fmt.Fprintf(c.ErrOrStderr(), "Skipped %s: %v\n", what, why)
}
