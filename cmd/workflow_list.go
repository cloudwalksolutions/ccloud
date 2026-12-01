package cmd

import (
	"fmt"
	"slices"
	"time"

	"github.com/spf13/cobra"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/rest"

	"github.com/cloudwalksolutions/ccloud/internal/cloud"
	"github.com/cloudwalksolutions/ccloud/internal/gateway"
	"github.com/cloudwalksolutions/ccloud/internal/workflows"
)

var runColumns = []string{"FLOW", "PR", "BRANCH", "SHA", "ID", "ELAPSED", "AGE"}

func workflowList(c *cobra.Command, region cloud.Region, app string, ci workflows.Runs) error {
	limit, _ := c.Flags().GetInt("limit")
	done := step(c, fmt.Sprintf("Reading %s's runs in %s", app, region.Name))
	runs, err := listRuns(c, region, app, ci)
	done(err, fmt.Sprintf("Read %s's runs", app))
	if err != nil {
		return err
	}
	if len(runs) == 0 {
		_, err := fmt.Fprintf(c.OutOrStdout(), "No runs for %s in %s.\n", app, region.Name)
		return err
	}
	now := time.Now()
	color := paletteFor(c.OutOrStdout())
	table := newTable(c.OutOrStdout(), append([]string{"STATUS"}, runColumns...)...)
	for _, run := range runs[:min(len(runs), limit)] {
		table.row(append([]string{color.status(run.Status.Phase)}, runCells(run, now)...)...)
	}
	return table.print()
}

type appRun struct {
	app string
	run workflows.Run
}

func workflowListAll(c *cobra.Command, home cloud.Cloud) error {
	apps, err := everyApp(c, home)
	if err != nil {
		return err
	}
	connected, running := ciConnections(c, home, apps)
	listed := eachApp(c, "Reading each app's runs", running, func(a gateway.App) ([]workflows.Run, error) {
		region, _ := ciRegion(home, a)
		return listRuns(c, region, a.Name, connected[region.Name].InNamespace("ci-"+a.Name))
	})
	var runs []appRun
	for _, l := range listed {
		for _, run := range l.found {
			runs = append(runs, appRun{app: l.app.Name, run: run})
		}
	}
	if len(runs) == 0 {
		_, err := fmt.Fprintln(c.OutOrStdout(), "No runs for any app you may read.")
		return err
	}
	slices.SortStableFunc(runs, func(a, b appRun) int {
		return b.run.Metadata.CreationTimestamp.Compare(a.run.Metadata.CreationTimestamp)
	})
	limit, _ := c.Flags().GetInt("limit")
	now := time.Now()
	color := paletteFor(c.OutOrStdout())
	table := newTable(c.OutOrStdout(), append([]string{"STATUS", "APP"}, runColumns...)...)
	for _, r := range runs[:min(len(runs), limit)] {
		table.row(append([]string{color.status(r.run.Status.Phase), r.app}, runCells(r.run, now)...)...)
	}
	return table.print()
}

func ciConnections(c *cobra.Command, home cloud.Cloud, apps []gateway.App) (map[string]workflows.Runs, []gateway.App) {
	connected := map[string]workflows.Runs{}
	unreachable := map[string]bool{}
	var running []gateway.App
	for _, a := range apps {
		region, ok := ciRegion(home, a)
		if !ok || unreachable[region.Name] {
			continue
		}
		if _, ok := connected[region.Name]; !ok {
			runs, err := connect(region, func(cfg *rest.Config) (workflows.Runs, error) { return workflows.In(cfg, "") })
			if err != nil {
				skipped(c, region.Name, err)
				unreachable[region.Name] = true
				continue
			}
			connected[region.Name] = runs
		}
		running = append(running, a)
	}
	return connected, running
}

func listRuns(c *cobra.Command, region cloud.Region, app string, ci workflows.Runs) ([]workflows.Run, error) {
	selector := labels.Set{}
	for _, flag := range []string{"flow", "pr"} {
		if value, _ := c.Flags().GetString(flag); value != "" {
			selector[flag] = value
		}
	}
	runs, err := ci.List(c.Context(), selector.String())
	if apierrors.IsForbidden(err) {
		err = fmt.Errorf("you may not read %s's runs in %s (ci-%s)", app, region.Name, app)
	}
	return runs, err
}

func runCells(run workflows.Run, now time.Time) []string {
	pr := ""
	if run.PR() != "" {
		pr = "#" + run.PR()
	}
	return []string{run.Flow(), pr, run.Branch(), short(run.SHA()), run.Name(),
		run.Elapsed(now).Round(time.Second).String(), age(now.Sub(run.Metadata.CreationTimestamp))}
}
