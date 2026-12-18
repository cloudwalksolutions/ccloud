package cmd

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/cloudwalksolutions/ccloud/internal/app"
	"github.com/cloudwalksolutions/ccloud/internal/cloud"
	"github.com/cloudwalksolutions/ccloud/internal/gateway"
)

func appInfoCmd(home cloud.Cloud) *cobra.Command {
	var app, region string
	var summary bool
	var weeks int
	command := &cobra.Command{
		Use:     "app [--summary] [--app <app>]",
		Short:   "An app's environments and where they serve; with --summary, its open pull requests and recent weeks",
		Example: "  ccloud app\n  ccloud app --summary --weeks 2",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			named, err := whichApp(c, home, app)
			if err != nil {
				return err
			}
			if summary {
				return summarize(c, home, region, named, weeks)
			}
			environments, err := everyRegionsEnvironments(c, home, named)
			if err != nil {
				return err
			}
			return printEnvironmentList(c, environments)
		},
	}
	command.PreRunE = func(c *cobra.Command, _ []string) error {
		if every, _ := c.Flags().GetBool("all-apps"); every && !summary {
			return errors.New("ccloud app list lists every app you may read; -A goes with --summary, to sum them all up")
		}
		return nil
	}
	appFlag(command, &app)
	orAllApps(home, command, func(c *cobra.Command, apps []gateway.App) error {
		return summarizeAll(c, home, apps, weeks)
	})
	command.Flags().StringVarP(&region, "region", "r", "", "with --summary, the region running the app's CI; with -A, the one region to ask; found for you when left out")
	command.Flags().BoolVar(&summary, "summary", false, "open pull requests with their checks, then how the last weeks went")
	command.Flags().IntVar(&weeks, "weeks", 4, "with --summary, how many weeks back to look")
	command.AddCommand(appListCmd(home))
	return command
}

func appListCmd(home cloud.Cloud) *cobra.Command {
	command := &cobra.Command{
		Use:     "list",
		Short:   "Every app you may read: its kind, tenant, repository, regions and environments",
		Example: "  ccloud app list",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			apps, err := everyApp(c, home)
			if err != nil {
				return err
			}
			if len(apps) == 0 {
				return noAppHosting(c, "")
			}
			return printApps(c, apps)
		},
	}
	command.Flags().StringP("region", "r", "", regionHelp(home)+"; every region when left out")
	return command
}

func printEnvironmentList(c *cobra.Command, environments app.Environments) error {
	byName := slices.SortedFunc(slices.Values(environments.All), func(a, b app.Environment) int { return strings.Compare(a.Name, b.Name) })
	table := newTable(c.OutOrStdout(), "ENV", "REGION", "URL", "DEPLOY")
	for _, e := range byName {
		table.row(e.Name, e.Region, e.URL, describeDeploy(e.Deploy))
	}
	return table.print()
}

func describeDeploy(d *app.Deploy) string {
	switch {
	case d == nil:
		return ""
	case d.State == "deploying":
		return fmt.Sprintf("deploying %s: %s", age(time.Since(d.Since)), d.Message)
	case d.Message != "":
		return d.State + ": " + d.Message
	default:
		return d.State + ", " + d.Health
	}
}

func printApps(c *cobra.Command, apps []gateway.App) error {
	table := newTable(c.OutOrStdout(), "APP", "KIND", "TENANT", "REPO", "REGIONS", "ENVIRONMENTS")
	for _, a := range apps {
		environments := app.Environments{All: a.Environments}
		var names []string
		for _, e := range slices.SortedStableFunc(slices.Values(a.Environments), app.Environment.Compare) {
			names = append(names, e.Name)
		}
		table.row(a.Name, a.Kind, a.Tenant, a.Repo, strings.Join(environments.Regions(), ", "), strings.Join(slices.Compact(names), ", "))
	}
	return table.print()
}

func summarizeAll(c *cobra.Command, home cloud.Cloud, apps []gateway.App, weeks int) error {
	var running []gateway.App
	for _, a := range apps {
		if _, ok := ciRegion(home, a); ok {
			running = append(running, a)
		}
	}
	if len(running) == 0 {
		_, err := fmt.Fprintln(c.OutOrStdout(), "No app you may read runs CI.")
		return err
	}
	summaries := eachApp(c, "Asking for each app's summary", running, func(a gateway.App) (gateway.Summary, error) {
		region, _ := ciRegion(home, a)
		return askSummary(c, home, region, a.Name, weeks)
	})
	out := c.OutOrStdout()
	table := newTable(out, "APP", "OPEN PRS", "FAILING", "MERGED", "OPEN→MERGE", "PROD DEPLOYS", "MERGE→PROD", "CI FIRST TRY")
	table.rightAlign(1, 2, 3, 4, 5, 6, 7)
	for _, read := range summaries {
		s := read.found
		table.row(read.app.Name, strconv.Itoa(len(s.Pulls)), strconv.Itoa(failing(s.Pulls)), strconv.Itoa(s.Flow.Merged),
			hours(s.Flow.OpenToMergeHours), strconv.Itoa(s.Delivery.Deploys), hours(s.Delivery.MergeToProdHours), firstTry(s.CI))
	}
	printed := table.print()
	_, err := fmt.Fprintf(out, "\nLast %s.\n", quantity(weeks, "week"))
	return errors.Join(printed, err)
}

func failing(pulls []gateway.Pull) int {
	count := 0
	for _, p := range pulls {
		if slices.ContainsFunc(p.Checks, func(check gateway.Check) bool { return failed(check.Status) }) {
			count++
		}
	}
	return count
}

func firstTry(flows []gateway.CIHealth) string {
	var runs, passed float64
	for _, flow := range flows {
		runs += float64(flow.Runs)
		passed += float64(flow.Runs) * flow.FirstTryPassRate
	}
	return share(passed, runs)
}

func ciRegion(home cloud.Cloud, a gateway.App) (cloud.Region, bool) {
	for _, e := range a.Environments {
		if e.Name == "ci" {
			region, _ := home.Find(e.Region)
			return region, true
		}
	}
	return cloud.Region{}, false
}

func askSummary(c *cobra.Command, home cloud.Cloud, region cloud.Region, app string, weeks int) (gateway.Summary, error) {
	signedIn, err := sessionOf(c).gateway(c, home, region)
	var s gateway.Summary
	if err == nil {
		s, err = signedIn.Summary(c.Context(), app, weeks)
	}
	if err != nil {
		return s, fmt.Errorf("asking %s for %s's summary: %w", region.Name, app, err)
	}
	return s, nil
}

func summarize(c *cobra.Command, home cloud.Cloud, name, app string, weeks int) error {
	region, err := regionFor(c, home, name, app, "ci")
	if err != nil {
		return err
	}
	done := step(c, fmt.Sprintf("Asking %s for %s's summary", region.Name, app))
	s, err := askSummary(c, home, region, app, weeks)
	done(err, fmt.Sprintf("Read %s's summary", app))
	if err != nil {
		return err
	}
	out := c.OutOrStdout()
	return errors.Join(printPulls(out, s.Pulls), printWeeks(out, s, weeks))
}

func printPulls(out io.Writer, pulls []gateway.Pull) error {
	if len(pulls) == 0 {
		_, err := fmt.Fprintln(out, "No open pull requests.")
		return err
	}
	color := paletteFor(out)
	table := newTable(out, "PR", "TITLE", "AUTHOR", "OPENED", "REVIEW", "CHECKS", "ENVIRONMENT")
	for _, p := range pulls {
		review := "waiting"
		switch {
		case p.Draft:
			review = "draft"
		case p.Reviewed:
			review = "reviewed"
		}
		checks := make([]string, len(p.Checks))
		for i, check := range p.Checks {
			checks[i] = color.status(check.Status) + " " + check.Flow
		}
		opened := age(time.Duration(p.OpenedHoursAgo * float64(time.Hour)))
		table.row("#"+strconv.Itoa(p.Number), p.Title, p.Author, opened, review, strings.Join(checks, "  "), p.Environment)
	}
	return table.print()
}

func printWeeks(out io.Writer, s gateway.Summary, weeks int) error {
	fmt.Fprintf(out, "\nLast %s:\n", quantity(weeks, "week"))
	table := newTable(out)
	table.row("  pull requests", fmt.Sprintf("%d merged; %s from open to merge; %s to a first review",
		s.Flow.Merged, hours(s.Flow.OpenToMergeHours), hours(s.Flow.FirstReviewHours)))
	table.row("  delivery", fmt.Sprintf("%s; %s from merge to prod", quantity(s.Delivery.Deploys, "prod deploy"), hours(s.Delivery.MergeToProdHours)))
	for _, ci := range s.CI {
		table.row("  "+ci.Flow, fmt.Sprintf("%s; median %s; %s pass first time; %s", quantity(ci.Runs, "run"),
			time.Duration(ci.MedianSeconds*float64(time.Second)).Round(time.Second), percent(ci.FirstTryPassRate), quantity(ci.Reruns, "rerun")))
	}
	return table.print()
}
