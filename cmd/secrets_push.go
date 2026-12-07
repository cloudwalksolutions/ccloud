package cmd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/spf13/cobra"
	"k8s.io/client-go/rest"

	"github.com/cloudwalksolutions/ccloud/internal/cloud"
	"github.com/cloudwalksolutions/ccloud/internal/dotenv"
	"github.com/cloudwalksolutions/ccloud/internal/externalsecrets"
	"github.com/cloudwalksolutions/ccloud/internal/keyshape"
	"github.com/cloudwalksolutions/ccloud/internal/secretmanager"
)

func secretsPushCmd(home cloud.Cloud) *cobra.Command {
	push := &cobra.Command{
		Use:     "push --env <env> [--dry-run] [--yes] [--force] KEY [KEY…]",
		Short:   "Add new versions of an environment's secrets from your local env file, only the keys you name",
		Example: "  ccloud secrets push -e feat-new-checkout --dry-run STRIPE_KEY\n  ccloud secrets push -e stage STRIPE_KEY STRIPE_PUBLIC_KEY",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(c *cobra.Command, keys []string) error {
			return secretsPush(c, home, keys)
		},
	}
	push.Flags().StringP("env", "e", "", "the environment whose secrets to set")
	push.Flags().StringP("region", "r", "", "the region running it; found for you when left out")
	push.Flags().String("file", home.Env.File, "the env file to read, from the repo's root")
	push.Flags().Bool("dry-run", false, "show what would change and push nothing")
	push.Flags().Bool("yes", false, "push without asking you to confirm")
	push.Flags().Bool("force", false, "push a value whose kind, live or test, does not match the environment")
	return push
}

type pushRequest struct {
	app, env, file  string
	dryRun, unasked bool
	vars            []dotenv.Var
}

func secretsPush(c *cobra.Command, home cloud.Cloud, keys []string) error {
	request, err := requested(c, home, keys)
	if err != nil {
		return err
	}
	targets, err := declaredTargets(c, home, request)
	if err != nil {
		return err
	}
	manager, err := secretManager(c, home, request.app, "pushed")
	if err != nil {
		return err
	}
	changes, err := planned(c, manager, request.app, targets)
	if err != nil {
		return googleRefusal(err, request.app, "pushed")
	}
	return pushPlanned(c, manager, request, changes)
}

func requested(c *cobra.Command, home cloud.Cloud, keys []string) (pushRequest, error) {
	root, app, err := appRepo(c, home)
	if err != nil {
		return pushRequest{}, err
	}
	env, err := namedEnv(c)
	if err != nil {
		return pushRequest{}, err
	}
	dryRun, _ := c.Flags().GetBool("dry-run")
	unasked, _ := c.Flags().GetBool("yes")
	if !dryRun && !unasked && !terminal(c.InOrStdin()) {
		return pushRequest{}, fmt.Errorf("pushing adds versions to %s's secrets; pass --dry-run to see what would change, or --yes to push without confirming", app)
	}
	file, _ := c.Flags().GetString("file")
	vars, err := valuesOf(root, file, keys)
	if err != nil {
		return pushRequest{}, err
	}
	if forced, _ := c.Flags().GetBool("force"); !forced {
		if err := mismatched(vars, env); err != nil {
			return pushRequest{}, err
		}
	}
	if env == "prod" {
		cautionAboutProdSecrets(c.ErrOrStderr(), app)
	}
	return pushRequest{app: app, env: env, file: file, dryRun: dryRun, unasked: unasked, vars: vars}, nil
}

func valuesOf(root, file string, keys []string) ([]dotenv.Var, error) {
	contents, _ := os.ReadFile(filepath.Join(root, file))
	values := dotenv.Values(string(contents))
	vars := make([]dotenv.Var, len(keys))
	for i, key := range keys {
		if values[key] == "" {
			return nil, fmt.Errorf("%s has no value in %s", key, file)
		}
		vars[i] = dotenv.Var{Name: key, Value: values[key]}
	}
	return vars, nil
}

func mismatched(vars []dotenv.Var, env string) error {
	expected := keyshape.Test
	if env == "prod" {
		expected = keyshape.Live
	}
	for _, v := range vars {
		if kind := keyshape.Kind(v.Value); kind != "" && kind != expected {
			return fmt.Errorf("%s looks like a %s key, which %s must not get; pass --force if you mean it", v.Name, kind, env)
		}
	}
	return nil
}

func cautionAboutProdSecrets(out io.Writer, app string) {
	fmt.Fprintln(out, paletteFor(out).red(fmt.Sprintf("CAUTION: these are %s's production secrets, and a wrong value breaks the live app at its next refresh.", app)))
}

type target struct {
	dotenv.Var
	secret externalsecrets.Secret
}

func declaredTargets(c *cobra.Command, home cloud.Cloud, r pushRequest) ([]target, error) {
	name, _ := c.Flags().GetString("region")
	region, err := regionFor(c, home, name, r.app, r.env)
	if err != nil {
		return nil, err
	}
	declared, err := secretsOf(c, home, region, r.app, r.env)
	if errors.Is(err, externalsecrets.ErrNoDeployment) {
		return nil, fmt.Errorf("%s's %s in %s runs no %s whose secrets to push", r.app, r.env, region.Name, home.Env.Deployment)
	}
	if err != nil {
		return nil, err
	}
	targets := make([]target, len(r.vars))
	for i, v := range r.vars {
		at := slices.IndexFunc(declared, func(s externalsecrets.Secret) bool { return s.Env == v.Name })
		if at < 0 {
			unread, found, err := findUnread(c, region, r, v.Name)
			if !found {
				return nil, cmp.Or(err, fmt.Errorf("%s's %s gives its %s no %s from a secret; declare it in the app's chart and deploy before pushing", r.app, r.env, home.Env.Container, v.Name))
			}
			declared, at = append(declared, unread), len(declared)
		}
		if home.Env.Publishes(declared[at].Name) {
			return nil, fmt.Errorf("the platform publishes %s itself; %s cannot set it", declared[at].Name, c.CommandPath())
		}
		targets[i] = target{Var: v, secret: declared[at]}
	}
	return targets, nil
}

func findUnread(c *cobra.Command, region cloud.Region, r pushRequest, env string) (unread externalsecrets.Secret, found bool, err error) {
	namespace, err := connect(region, func(cfg *rest.Config) (externalsecrets.Namespace, error) {
		return externalsecrets.In(cfg, r.env+"-"+r.app)
	})
	if err == nil {
		unread, found, err = namespace.FindUnread(c.Context(), env)
	}
	return unread, found, err
}

const (
	firstVersion = "first version"
	changed      = "changed"
	unchanged    = "unchanged"
)

type change struct {
	target
	was, state string
}

func (c change) pending() bool { return c.state != unchanged }

var errNoSecret = errors.New("no such secret")

func planned(c *cobra.Command, manager secretmanager.Client, named string, targets []target) (changes []change, err error) {
	done := step(c, fmt.Sprintf("Reading %d of %s's secrets from Google Secret Manager", len(targets), named))
	defer func() { done(err, fmt.Sprintf("Read %d of %s's secrets", len(targets), named)) }()
	changes = make([]change, len(targets))
	failures := make([]error, len(targets))
	secrets := make([]externalsecrets.Secret, len(targets))
	var reading sync.WaitGroup
	for i, t := range targets {
		secrets[i] = t.secret
		reading.Go(func() { changes[i], failures[i] = current(c.Context(), manager, t) })
	}
	reading.Wait()
	if err = refused(named, "read", secrets, failures); err != nil {
		return nil, fmt.Errorf("%w, so nothing was pushed", err)
	}
	for i, secret := range secrets {
		if errors.Is(failures[i], errNoSecret) {
			return nil, fmt.Errorf("no secret %s in %s; the app's project must declare it before a version can be added", secret.Name, secret.Project)
		}
		if failures[i] != nil {
			return nil, fmt.Errorf("reading %s from %s: %w", secret.Name, secret.Project, failures[i])
		}
	}
	return changes, nil
}

func current(ctx context.Context, manager secretmanager.Client, t target) (change, error) {
	was, err := manager.Access(ctx, t.secret.Project, t.secret.Name)
	if !errors.Is(err, secretmanager.StatusError{Code: http.StatusNotFound}) {
		state := changed
		if was == t.Value {
			state = unchanged
		}
		return change{target: t, was: was, state: state}, err
	}
	exists, err := manager.Exists(ctx, t.secret.Project, t.secret.Name)
	if err == nil && !exists {
		err = errNoSecret
	}
	return change{target: t, state: firstVersion}, err
}

func pushPlanned(c *cobra.Command, manager secretmanager.Client, r pushRequest, changes []change) error {
	out := c.OutOrStdout()
	project := changes[0].secret.Project
	destination := fmt.Sprintf("%s's %s secrets in %s", r.app, r.env, project)
	pending := slices.DeleteFunc(slices.Clone(changes), func(c change) bool { return !c.pending() })
	if len(pending) == 0 {
		_, err := fmt.Fprintf(out, "%s already matches %s.\n", r.file, destination)
		return err
	}
	fmt.Fprint(out, plan(out, changes, r.file, destination))
	if r.dryRun {
		_, err := fmt.Fprintln(out, "Nothing was pushed: --dry-run.")
		return err
	}
	if !r.unasked {
		if err := typeToConfirm(c, r.env, "push", "pushed", fmt.Sprintf("This adds %s in %s.", quantity(len(pending), "version"), project)); err != nil {
			return err
		}
	}
	if err := push(c, manager, r.app, pending); err != nil {
		return err
	}
	_, err := fmt.Fprintf(out, "Pushed %s to %s; %s reads %s %s.\n", quantity(len(pending), "secret"), project, r.env, pronoun(len(pending)), within(pending[0].secret.Refresh))
	return err
}

func plan(out io.Writer, changes []change, file, destination string) string {
	color := paletteFor(out)
	table := newTable(out)
	for _, c := range changes {
		switch c.state {
		case changed:
			table.row("  "+c.Name, c.secret.Name, color.yellow(c.state), truncated(c.was)+" → "+truncated(c.Value))
		case firstVersion:
			table.row("  "+c.Name, c.secret.Name, color.green(c.state), truncated(c.Value))
		default:
			table.row("  "+c.Name, c.secret.Name, c.state)
		}
	}
	return fmt.Sprintf("%s → %s:\n", file, destination) + table.String()
}

func pronoun(n int) string {
	if n == 1 {
		return "it"
	}
	return "them"
}

func within(refresh string) string {
	if refresh == "" {
		return "at its next refresh"
	}
	return "within " + refresh
}

func push(c *cobra.Command, manager secretmanager.Client, named string, pending []change) (err error) {
	project := pending[0].secret.Project
	done := step(c, fmt.Sprintf("Adding %s in %s", quantity(len(pending), "version"), project))
	defer func() { done(err, fmt.Sprintf("Added %s in %s", quantity(len(pending), "version"), project)) }()
	failures := make([]error, len(pending))
	secrets := make([]externalsecrets.Secret, len(pending))
	var adding sync.WaitGroup
	for i, p := range pending {
		secrets[i] = p.secret
		adding.Go(func() { failures[i] = manager.AddVersion(c.Context(), p.secret.Project, p.secret.Name, p.Value) })
	}
	adding.Wait()
	if err = refused(named, "push", secrets, failures); err != nil {
		return err
	}
	for i, secret := range secrets {
		if failures[i] != nil {
			return fmt.Errorf("adding a version of %s in %s: %w", secret.Name, secret.Project, failures[i])
		}
	}
	return nil
}
