package cmd

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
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
	done := step(c, fmt.Sprintf("Reading %s's runs in %s", app, region.Name))
	found, err := listRuns(c, region, app, ci)
	done(err, fmt.Sprintf("Read %s's runs", app))
	if err != nil {
		return err
	}
	runs := make([]appRun, len(found))
	for i, run := range found {
		runs[i] = appRun{app: app, region: region.Name, run: run}
	}
	return printRuns(c, runs, fmt.Sprintf("No runs for %s in %s.", app, region.Name), false)
}

type listedRun struct {
	App        string    `json:"app"`
	Region     string    `json:"region"`
	ID         string    `json:"id"`
	Flow       string    `json:"flow"`
	Status     string    `json:"status"`
	PR         string    `json:"pr"`
	Branch     string    `json:"branch"`
	SHA        string    `json:"sha"`
	CreatedAt  time.Time `json:"createdAt"`
	StartedAt  time.Time `json:"startedAt,omitzero"`
	FinishedAt time.Time `json:"finishedAt,omitzero"`
}

func listRun(r appRun) listedRun {
	run := r.run
	return listedRun{
		App:        r.app,
		Region:     r.region,
		ID:         run.Name(),
		Flow:       run.Flow(),
		Status:     strings.ToLower(run.Status.Phase),
		PR:         run.PR(),
		Branch:     run.Branch(),
		SHA:        run.SHA(),
		CreatedAt:  run.Metadata.CreationTimestamp,
		StartedAt:  run.Status.StartedAt,
		FinishedAt: run.Status.FinishedAt,
	}
}

type appRun struct {
	app    string
	region string
	run    workflows.Run
}

func workflowListAll(c *cobra.Command, home cloud.Cloud, apps []gateway.App) error {
	connected, running := ciConnections(c, home, apps)
	listed := eachApp(c, "Reading each app's runs", running, func(a gateway.App) ([]workflows.Run, error) {
		region, _ := ciRegion(home, a)
		return listRuns(c, region, a.Name, connected[region.Name].InNamespace("ci-"+a.Name))
	})
	var runs []appRun
	for _, l := range listed {
		region, _ := ciRegion(home, l.app)
		for _, run := range l.found {
			runs = append(runs, appRun{app: l.app.Name, region: region.Name, run: run})
		}
	}
	slices.SortStableFunc(runs, func(a, b appRun) int {
		return b.run.Metadata.CreationTimestamp.Compare(a.run.Metadata.CreationTimestamp)
	})
	return printRuns(c, runs, "No runs for any app you may read.", true)
}

func runsOutput(c *cobra.Command, _ []string) error {
	if format, _ := c.Flags().GetString("output"); format != "table" && format != "json" {
		return fmt.Errorf("output is table or json, not %q", format)
	}
	return nil
}

func printRuns(c *cobra.Command, runs []appRun, none string, namingApps bool) error {
	limit, _ := c.Flags().GetInt("limit")
	newest := runs[:min(len(runs), limit)]
	if format, _ := c.Flags().GetString("output"); format == "json" {
		listed := make([]listedRun, len(newest))
		for i, r := range newest {
			listed[i] = listRun(r)
		}
		return json.NewEncoder(c.OutOrStdout()).Encode(listed)
	}
	if len(runs) == 0 {
		_, err := fmt.Fprintln(c.OutOrStdout(), none)
		return err
	}
	now := time.Now()
	color := paletteFor(c.OutOrStdout())
	columns := []string{"STATUS"}
	if namingApps {
		columns = append(columns, "APP", "REGION")
	}
	table := newTable(c.OutOrStdout(), append(columns, runColumns...)...)
	for _, r := range newest {
		cells := []string{color.status(r.run.Status.Phase)}
		if namingApps {
			cells = append(cells, r.app, r.region)
		}
		table.row(append(cells, runCells(r.run, now)...)...)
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
	if branch, _ := c.Flags().GetString("branch"); branch != "" {
		runs = slices.DeleteFunc(runs, func(run workflows.Run) bool { return run.Branch() != branch })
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
