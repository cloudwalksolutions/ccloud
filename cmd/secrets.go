package cmd

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/spf13/cobra"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/yaml"

	"github.com/cloudwalksolutions/ccloud/internal/app"
	"github.com/cloudwalksolutions/ccloud/internal/cloud"
	"github.com/cloudwalksolutions/ccloud/internal/dotenv"
	"github.com/cloudwalksolutions/ccloud/internal/externalsecrets"
	"github.com/cloudwalksolutions/ccloud/internal/repo"
	"github.com/cloudwalksolutions/ccloud/internal/secretmanager"
)

func secretsCmd(home cloud.Cloud) *cobra.Command {
	secrets := &cobra.Command{
		Use:   "secrets",
		Short: "Your app's secrets: copy them into your local env file, and push changed ones back",
	}
	pull := &cobra.Command{
		Use:     "pull [--env <env>] [--file <file>] [--force]",
		Short:   "Write the secrets an environment's API gets into your local env file, or for stage and prod a file you name",
		Example: "  ccloud secrets pull\n  ccloud secrets pull -e feat-new-checkout --force\n  ccloud secrets pull -e dev\n  ccloud secrets pull -e prod --file prod.env",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			return secretsPull(c, home)
		},
	}
	pull.Flags().StringP("env", "e", "", "the environment to copy, or dev for the dev project's secrets; the app's only feature environment when left out")
	pull.Flags().StringP("region", "r", "", "the region running it; found for you when left out")
	pull.Flags().BoolP("force", "f", false, "replace values in your env file that differ from the environment's")
	pull.Flags().String("file", home.Env.File, "the env file to write, from the repo's root; stage and prod need one named")
	secrets.AddCommand(pull, secretsPushCmd(home))
	return secrets
}

func appRepo(c *cobra.Command, home cloud.Cloud) (string, string, error) {
	wd, _ := os.Getwd()
	root, app, err := repo.App(wd, home.AppDir())
	if err == nil && app == "" {
		err = fmt.Errorf("run %s inside the app's repo", c.CommandPath())
	}
	return root, app, err
}

func secretsPull(c *cobra.Command, home cloud.Cloud) error {
	root, app, err := appRepo(c, home)
	if err != nil {
		return err
	}
	asked, _ := c.Flags().GetString("env")
	if brake := findSecretsBrake(root, home.AppDir()); brake != "" && outlastsBranches(asked) {
		return fmt.Errorf("pulling %s's secrets is turned off by %s", asked, brake)
	}
	if outlastsBranches(asked) && !c.Flags().Changed("file") {
		return fmt.Errorf("%s's secrets go only into a file you name; pass --file", asked)
	}
	find := declaredSecrets
	if asked == "dev" && home.Env.DevSecrets.DeclaredIn != "" {
		find = devSecrets
	}
	secrets, env, where, err := find(c, home, app, asked)
	if err != nil {
		return err
	}
	vars, err := fetch(c, home, app, asked, secrets)
	if err != nil {
		return err
	}
	source := fmt.Sprintf("%s's %s in %s", app, env, where)
	file, _ := c.Flags().GetString("file")
	path := filepath.Join(root, file)
	existing, _ := os.ReadFile(path)
	force, _ := c.Flags().GetBool("force")
	merged, changes := dotenv.Merge(string(existing), vars, force)
	if len(changes.Differ) > 0 {
		return differs(changes, file, fmt.Sprintf("%s's %s", app, env))
	}
	err = errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(merged), 0o600))
	if err == nil {
		out := c.OutOrStdout()
		_, err = fmt.Fprint(out, report(paletteFor(out), changes, file, source))
	}
	if err == nil && env == "prod" {
		errs := c.ErrOrStderr()
		fmt.Fprintln(errs, paletteFor(errs).red(fmt.Sprintf("CAUTION: these are %s's production secrets, and %s now holds live credentials.", app, file)))
	}
	return err
}

func declaredSecrets(c *cobra.Command, home cloud.Cloud, named, asked string) ([]externalsecrets.Secret, string, string, error) {
	env, region, err := featureEnv(c, home, named, asked)
	if err != nil {
		return nil, "", "", err
	}
	secrets, err := secretsOf(c, home, region, named, env)
	if errors.Is(err, externalsecrets.ErrNoDeployment) {
		err = fmt.Errorf("%s's %s in %s runs no %s to copy", named, env, region.Name, home.Env.Deployment)
	}
	return secrets, env, region.Name, err
}

func devSecrets(c *cobra.Command, home cloud.Cloud, named, _ string) ([]externalsecrets.Secret, string, string, error) {
	dev := home.Env.DevSecrets
	environments, err := everyRegionsEnvironments(c, home, named)
	var declaring, holding cloud.Region
	if err == nil {
		declaring, err = findHost(home, environments, dev.DeclaredIn)
	}
	var secrets []externalsecrets.Secret
	if err == nil {
		secrets, err = secretsOf(c, home, declaring, named, dev.DeclaredIn)
	}
	if err == nil {
		holding, err = findHost(home, environments, dev.ProjectIn)
	}
	var namespace externalsecrets.Namespace
	if err == nil {
		namespace, err = connect(holding, func(cfg *rest.Config) (externalsecrets.Namespace, error) {
			return externalsecrets.In(cfg, dev.ProjectIn+"-"+named)
		})
	}
	var project string
	if err == nil {
		project, err = namespace.Project(c.Context(), dev.Store)
	}
	for i := range secrets {
		secrets[i].Project = project
	}
	return secrets, "dev secrets", project, err
}

func findHost(home cloud.Cloud, environments app.Environments, env string) (cloud.Region, error) {
	found, err := environments.Named(env)
	region, unknown := home.Find(found.Region)
	return region, cmp.Or(err, unknown)
}

func outlastsBranches(env string) bool { return app.Environment{Name: env}.Lasting() }

func findSecretsBrake(root, appDir string) string {
	if only, err := strconv.ParseBool(os.Getenv("CCLOUD_DEV_SECRETS_ONLY")); err == nil {
		if only {
			return "CCLOUD_DEV_SECRETS_ONLY"
		}
		return ""
	}
	home, _ := os.UserHomeDir()
	for _, config := range []struct{ path, shown string }{
		{filepath.Join(root, appDir, "app.yaml"), "devSecretsOnly in " + filepath.Join(appDir, "app.yaml")},
		{filepath.Join(home, ".config", "ccloud", "config.yaml"), "devSecretsOnly in ~/.config/ccloud/config.yaml"},
	} {
		var set struct {
			DevSecretsOnly *bool `json:"devSecretsOnly"`
		}
		contents, _ := os.ReadFile(config.path)
		_ = yaml.Unmarshal(contents, &set)
		if set.DevSecretsOnly == nil {
			continue
		}
		if *set.DevSecretsOnly {
			return config.shown
		}
		return ""
	}
	return ""
}

func differs(changes dotenv.Changes, file, source string) error {
	differ := make([]string, len(changes.Differ))
	for i, d := range changes.Differ {
		differ[i] = fmt.Sprintf("  %s  %s → %s", d.Name, truncated(d.Was), truncated(d.Is))
	}
	return fmt.Errorf("%s differs from %s; pass --force to replace:\n%s", file, source, strings.Join(differ, "\n"))
}

func secretsOf(c *cobra.Command, home cloud.Cloud, region cloud.Region, app, env string) (secrets []externalsecrets.Secret, err error) {
	done := step(c, fmt.Sprintf("Asking %s which secrets %s's %s gets", region.Name, app, env))
	defer func() { done(err, fmt.Sprintf("%s's %s gets %d secrets", app, env, len(secrets))) }()
	namespace, err := connect(region, func(cfg *rest.Config) (externalsecrets.Namespace, error) {
		return externalsecrets.In(cfg, env+"-"+app)
	})
	if err != nil {
		return nil, err
	}
	return namespace.Secrets(c.Context(), home.Env.Deployment, home.Env.Container)
}

func report(color palette, changes dotenv.Changes, file, source string) string {
	if len(changes.Added)+len(changes.Changed) == 0 {
		return file + " already matches " + source + ".\n"
	}
	lines := file + ", from " + source + ":\n"
	for _, name := range changes.Added {
		lines += "  " + color.green("added  ") + "  " + name + "\n"
	}
	for _, name := range changes.Changed {
		lines += "  " + color.yellow("changed") + "  " + name + "\n"
	}
	if changes.Unchanged > 0 {
		lines += fmt.Sprintf("%d unchanged.\n", changes.Unchanged)
	}
	return lines
}

var errGoogleRefused = errors.New("your Google sign-in was refused")

func fetch(c *cobra.Command, home cloud.Cloud, app, env string, secrets []externalsecrets.Secret) ([]dotenv.Var, error) {
	manager, err := secretManager(c, home, app, "pulled")
	if err != nil {
		return nil, err
	}
	vars, err := read(c, manager, app, env, secrets)
	return vars, googleRefusal(err, app, "pulled")
}

func googleRefusal(err error, app, nothingWas string) error {
	if errors.Is(err, errGoogleRefused) {
		return fmt.Errorf("your Google sign-in was refused for %s's secrets, so nothing was %s", app, nothingWas)
	}
	return err
}

func secretManager(c *cobra.Command, home cloud.Cloud, app, nothingWas string) (secretmanager.Client, error) {
	token, err := googleToken(c)
	if err != nil {
		token, err = signInToGoogle(c, fmt.Sprintf("to read %s's secrets", app), "nothing was "+nothingWas)
	}
	return secretmanager.Client{URL: home.Env.SecretManager, Token: token}, err
}

func googleToken(c *cobra.Command) (string, error) {
	token, err := exec.CommandContext(c.Context(), "gcloud", "auth", "application-default", "print-access-token").Output()
	return strings.TrimSpace(string(token)), err
}

func signInToGoogle(c *cobra.Command, why, otherwise string) (string, error) {
	done := step(c, "Signing you in to Google "+why)
	login := exec.CommandContext(c.Context(), "gcloud", "auth", "application-default", "login")
	login.Stdin, login.Stdout, login.Stderr = c.InOrStdin(), c.ErrOrStderr(), c.ErrOrStderr()
	err := login.Run()
	var token string
	if err == nil {
		token, err = googleToken(c)
	}
	done(err, "Signed in to Google")
	if err != nil {
		return "", fmt.Errorf("signing in to Google failed, so %s", otherwise)
	}
	return token, nil
}

func read(c *cobra.Command, manager secretmanager.Client, named, env string, secrets []externalsecrets.Secret) (vars []dotenv.Var, err error) {
	done := step(c, fmt.Sprintf("Reading %d of %s's secrets from Google Secret Manager", len(secrets), named))
	defer func() { done(err, fmt.Sprintf("Read %d of %s's secrets", len(secrets), named)) }()
	vars = make([]dotenv.Var, len(secrets))
	failures := make([]error, len(secrets))
	var reading sync.WaitGroup
	for i, secret := range secrets {
		vars[i].Name = secret.Env
		reading.Go(func() { vars[i].Value, failures[i] = manager.Access(c.Context(), secret.Project, secret.Name) })
	}
	reading.Wait()
	if err = refused(named, "read", secrets, failures); err != nil {
		if !errors.Is(err, errGoogleRefused) && !outlastsBranches(env) {
			err = fmt.Errorf("%w; ask to be added to %s's developers", err, named)
		}
		return nil, err
	}
	for i, secret := range secrets {
		if failures[i] != nil {
			return nil, fmt.Errorf("reading %s from %s: %w", secret.Name, secret.Project, failures[i])
		}
	}
	return vars, nil
}

func refused(named, verb string, secrets []externalsecrets.Secret, failures []error) error {
	var denied []string
	for i, secret := range secrets {
		if errors.Is(failures[i], secretmanager.StatusError{Code: http.StatusUnauthorized}) {
			return errGoogleRefused
		}
		if errors.Is(failures[i], secretmanager.StatusError{Code: http.StatusForbidden}) {
			denied = append(denied, secret.Name)
		}
	}
	if len(denied) > 0 {
		return fmt.Errorf("you may not %s %s's %s in %s", verb, named, app.And(denied), secrets[0].Project)
	}
	return nil
}

func featureEnv(c *cobra.Command, home cloud.Cloud, named, env string) (string, cloud.Region, error) {
	if env != "" {
		name, _ := c.Flags().GetString("region")
		region, err := regionFor(c, home, name, named, env)
		return env, region, err
	}
	environments, err := everyRegionsEnvironments(c, home, named)
	if err != nil {
		return "", cloud.Region{}, err
	}
	feature, err := environments.Feature()
	if err != nil {
		return "", cloud.Region{}, err
	}
	region, err := home.Find(feature.Region)
	return feature.Name, region, err
}
