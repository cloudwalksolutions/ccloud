package cmd

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/rest"

	"github.com/cloudwalksolutions/ccloud/internal/cloud"
	"github.com/cloudwalksolutions/ccloud/internal/database"
	"github.com/cloudwalksolutions/ccloud/internal/workflows"
)

func dbBackupCmd(home cloud.Cloud) *cobra.Command {
	backup := appCmd(home, &cobra.Command{
		Use:     "backup --env <env> [--app <app>] [--note <text>]",
		Short:   "Back an environment's database up now, in full, and copy it off-site",
		Example: "  ccloud db backup -e stage --note \"before the migration\"",
	}, namedEnv, findNamespace(home, func(c *cobra.Command, region cloud.Region, app, env, namespace string) error {
		return dbBackup(c, home, region, app, env, namespace)
	}))
	backup.Flags().StringP("env", "e", "", "the environment: stage or prod, for admins")
	backup.Flags().String("note", "", "a note kept with the backup, shown when you list backups")
	return backup
}

func dbBackup(c *cobra.Command, home cloud.Cloud, region cloud.Region, app, env, namespace string) error {
	note, _ := c.Flags().GetString("note")
	if strings.ContainsAny(note, "\"\\\n\r") {
		return fmt.Errorf("a note may not hold quotes, backslashes or line breaks: %q", note)
	}
	if env == "prod" {
		cautionAboutProd(c.ErrOrStderr(), app)
	}
	err := runWorkflow(c, c.OutOrStdout(), region, app, namespace, home.Database.Backup,
		"following it until the backup is off-site. Ctrl-C stops watching, not the backup", workflows.Parameter{Name: "note", Value: note})
	if apierrors.IsForbidden(err) {
		err = fmt.Errorf("you may not back up %s's %s database in %s", app, env, region.Name)
	}
	if err != nil {
		return err
	}
	_, backups, err := backupsOf(c, home, region, app, env, namespace)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.OutOrStdout(), "Backed up %s's %s database in %s, and copied it off-site:\n", app, env, region.Name)
	return printBackup(c.OutOrStdout(), backups[len(backups)-1])
}

func backupsOf(c *cobra.Command, home cloud.Cloud, region cloud.Region, app, env, namespace string, options ...string) (database.Database, []database.Backup, error) {
	db, err := connect(region, func(cfg *rest.Config) (database.Database, error) { return database.In(cfg, namespace, home.Database) })
	var pod string
	if err == nil {
		pod, err = db.Primary(c.Context())
	}
	if err != nil {
		return db, nil, fmt.Errorf("%s's %s database has %w in %s", app, env, err, region.Name)
	}
	backups, err := db.Backups(c.Context(), pod, options...)
	return db, backups, err
}

func printBackup(out io.Writer, backup database.Backup) error {
	table := newTable(out)
	table.row("  label", backup.Label)
	table.row("  finished", age(time.Since(backup.Finished)))
	table.row("  size", memory(float64(backup.Stored)))
	table.row("  note", backup.Note)
	return table.print()
}
