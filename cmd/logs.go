package cmd

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/cloudwalksolutions/ccloud/internal/app"
	"github.com/cloudwalksolutions/ccloud/internal/cloud"
	"github.com/cloudwalksolutions/ccloud/internal/gateway"
)

const idpHelp = "the environment's identity provider, such as its sign-in service, rather than the app"

func logsCmd(home cloud.Cloud) *cobra.Command {
	command := appCmd(home, &cobra.Command{
		Use:     "logs --env <env> [--app <app>]",
		Short:   "Read an app's logs in one environment, as far back as they are kept",
		Example: "  ccloud logs -e prod --level error --since 6h",
	}, namedEnv, func(c *cobra.Command, region cloud.Region, app string) error {
		return readLogs(c, home, region, app)
	})
	flags := command.Flags()
	flags.StringP("env", "e", "", envHelp)
	flags.Bool("idp", false, idpHelp)
	flags.Duration("since", time.Hour, "how far back to read")
	flags.String("since-time", "", "read from this time, such as 2026-10-26T07:00:00Z, rather than --since ago")
	flags.String("until", "", "read up to this time, or a while ago such as 10m; now when left out")
	flags.Int("tail", 200, "at most this many lines, the newest")
	flags.String("pod", "", "only pods whose name starts with this")
	flags.StringArrayP("container", "c", nil, "only this container; repeat for several")
	flags.StringP("grep", "g", "", "only lines containing this text")
	flags.StringP("regex", "E", "", "only lines matching this regular expression")
	flags.StringP("level", "l", "", "only errors (error) or errors and warnings (warn)")
	flags.BoolP("follow", "f", false, "keep reading new lines until you press Ctrl-C")
	flags.Bool("fail-on-match", false, "exit non-zero when any line matched, such as with --level error in a script")
	flags.StringP("output", "o", "pretty", "pretty, raw (each line as stored) or json (one entry per line)")
	command.AddCommand(logContainersCmd(home))
	return command
}

func logContainersCmd(home cloud.Cloud) *cobra.Command {
	command := appCmd(home, &cobra.Command{
		Use:     "containers --env <env> [--app <app>]",
		Short:   "List the containers an environment has logged in the last day, to pick from with -c",
		Example: "  ccloud logs containers -e stage",
	}, namedEnv, func(c *cobra.Command, region cloud.Region, app string) error {
		env, _ := c.Flags().GetString("env")
		namespace, err := namespaceToRead(c, home, region, app, env)
		if err != nil {
			return err
		}
		done := step(c, fmt.Sprintf("Reading which containers %s's %s logged in %s", app, nameSource(c, env), region.Name))
		signedIn, err := sessionOf(c).gateway(c, home, region)
		var containers []string
		if err == nil {
			containers, err = signedIn.Containers(c.Context(), url.Values{
				"namespace": {namespace},
				"start":     {time.Now().Add(-24 * time.Hour).UTC().Format(time.RFC3339)},
			})
		}
		done(err, fmt.Sprintf("%s's %s logged %s", app, nameSource(c, env), quantity(len(containers), "container")))
		for _, container := range containers {
			fmt.Fprintln(c.OutOrStdout(), container)
		}
		return err
	})
	command.Flags().StringP("env", "e", "", envHelp)
	command.Flags().Bool("idp", false, idpHelp)
	return command
}

func nameSource(c *cobra.Command, env string) string {
	if idp, _ := c.Flags().GetBool("idp"); idp {
		return env + " identity provider"
	}
	return env
}

func namedEnv(c *cobra.Command) (string, error) {
	env, _ := c.Flags().GetString("env")
	if env == "" {
		return "", fmt.Errorf("which environment? %s --env <env>, such as prod, stage, ci or a feature environment's name", c.CommandPath())
	}
	return env, nil
}

func readLogs(c *cobra.Command, home cloud.Cloud, region cloud.Region, app string) error {
	env, _ := c.Flags().GetString("env")
	reader := &logReader{c: c, home: home, region: region}
	err := reader.signIn()
	var namespace string
	if err == nil {
		namespace, err = namespaceToRead(c, home, region, app, env)
	}
	if c.Context().Err() != nil {
		return nil
	}
	if err != nil {
		return err
	}
	query, err := logsQuery(c, namespace)
	if err != nil {
		return err
	}
	follow, _ := c.Flags().GetBool("follow")
	strict, _ := c.Flags().GetBool("fail-on-match")
	printer, err := printerFor(c)
	if err != nil {
		return err
	}
	done := step(c, fmt.Sprintf("Reading %s's %s logs in %s", app, nameSource(c, env), region.Name))
	page, err := reader.read(query)
	done(err, fmt.Sprintf("Read %s of %s's %s logs", quantity(len(page.Entries), "line"), app, nameSource(c, env)))
	if c.Context().Err() != nil {
		return nil
	}
	if err != nil {
		return mayNotRead(err, app, env, region)
	}
	entries := page.Entries
	for _, entry := range entries {
		printer.print(entry)
	}
	switch {
	case strict && len(entries) > 0:
		return fmt.Errorf("%s matched", quantity(len(entries), "line"))
	case follow:
		from, printed := time.Now().UTC(), map[gateway.Entry]bool{}
		if len(entries) > 0 {
			from = entries[len(entries)-1].Time
		}
		for _, entry := range entries {
			printed[entry] = entry.Time.Equal(from)
		}
		return followLogs(c, reader, query, &tail{printer: printer, from: from, printed: printed, strict: strict}, app, env, region)
	}
	finishPage(c, page, printer.format)
	return nil
}

func namespaceToRead(c *cobra.Command, home cloud.Cloud, region cloud.Region, named, env string) (string, error) {
	environments, err := environmentsIn(c, home, region, named)
	var environment app.Environment
	if err == nil {
		environment, err = environments.Named(env)
	}
	if idp, _ := c.Flags().GetBool("idp"); err != nil || !idp {
		return environment.Namespace, err
	}
	return environments.IdentityProviderOf(environment)
}

func printerFor(c *cobra.Command) (logPrinter, error) {
	format, _ := c.Flags().GetString("output")
	if !slices.Contains([]string{"pretty", "raw", "json"}, format) {
		return logPrinter{}, fmt.Errorf("output is pretty, raw or json, not %q", format)
	}
	return logPrinter{out: c.OutOrStdout(), format: format, color: paletteFor(c.OutOrStdout())}, nil
}

func finishPage(c *cobra.Command, page gateway.Page, format string) {
	entries := page.Entries
	if format == "json" && len(entries) > 0 {
		_ = json.NewEncoder(c.OutOrStdout()).Encode(map[string]string{"next": entries[len(entries)-1].Time.Add(time.Nanosecond).UTC().Format(time.RFC3339Nano)})
	}
	if page.Truncated {
		fmt.Fprintf(c.ErrOrStderr(), "Showed the newest %s; raise --tail or narrow --since or --until for more.\n", quantity(len(entries), "line"))
	}
}

var errMatched = errors.New("a line matched")

type tail struct {
	printer logPrinter
	from    time.Time
	printed map[gateway.Entry]bool
	strict  bool
	fresh   bool
}

func (t *tail) take(entry gateway.Entry) error {
	if t.printed[entry] {
		return nil
	}
	if entry.Time.After(t.from) {
		t.from, t.printed = entry.Time, map[gateway.Entry]bool{}
	}
	t.printed[entry] = true
	t.printer.print(entry)
	t.fresh = true
	if t.strict {
		return errMatched
	}
	return nil
}

func followLogs(c *cobra.Command, reader *logReader, query url.Values, t *tail, app, env string, region cloud.Region) error {
	for _, key := range []string{"limit", "direction", "end"} {
		query.Del(key)
	}
	wait, signedInAgain := time.Second, false
	fmt.Fprintln(c.ErrOrStderr(), "Following new lines; Ctrl-C stops.")
	for {
		query.Set("start", t.from.UTC().Format(time.RFC3339Nano))
		t.fresh = false
		end, err := reader.stream(query, t.take)
		if t.fresh {
			wait = time.Second
		}
		var refused gateway.Refused
		errors.As(err, &refused)
		switch {
		case c.Context().Err() != nil:
			return nil
		case errors.Is(err, errMatched), errors.Is(err, gateway.ErrNotLogs), reader.signedIn == nil:
			return err
		case end == "max duration":
			continue
		case end == "access revoked":
			return fmt.Errorf("you may no longer read %s's %s logs in %s", app, env, region.Name)
		case refused.Status == http.StatusUnauthorized && !signedInAgain:
			reader.signedIn, signedInAgain = nil, true
			sessionOf(c).forget(region)
			continue
		case refused.Status >= 400 && refused.Status < 500:
			return mayNotRead(err, app, env, region)
		}
		if !waitToReconnect(c, cmp.Or(end, fmt.Sprint(err)), wait) {
			return nil
		}
		wait = min(2*wait, 30*time.Second)
	}
}

func waitToReconnect(c *cobra.Command, lost string, wait time.Duration) bool {
	fmt.Fprintf(c.ErrOrStderr(), "Lost the log stream (%s); reconnecting in %s.\n", lost, wait)
	select {
	case <-c.Context().Done():
		return false
	case <-time.After(wait):
		return true
	}
}

func mayNotRead(err error, app, env string, region cloud.Region) error {
	var refused gateway.Refused
	if errors.As(err, &refused) && refused.Status == http.StatusForbidden {
		err = fmt.Errorf("you may not read %s's %s logs in %s: %s", app, env, region.Name, refused.Reason)
	}
	return err
}

func logsQuery(c *cobra.Command, namespace string) (url.Values, error) {
	flags := c.Flags()
	since, _ := flags.GetDuration("since")
	tail, _ := flags.GetInt("tail")
	query := url.Values{
		"namespace": {namespace},
		"start":     {time.Now().Add(-since).UTC().Format(time.RFC3339)},
		"limit":     {strconv.Itoa(tail)},
		"direction": {"backward"},
	}
	if start, _ := flags.GetString("since-time"); start != "" {
		query.Set("start", start)
	}
	if until, _ := flags.GetString("until"); until != "" {
		end, err := endOf(until)
		if err != nil {
			return nil, err
		}
		query.Set("end", end)
	}
	for flag, param := range map[string]string{"pod": "pod", "grep": "contains", "regex": "regex", "level": "level"} {
		if value, _ := flags.GetString(flag); value != "" {
			query.Set(param, value)
		}
	}
	if containers, _ := flags.GetStringArray("container"); len(containers) > 0 {
		query["container"] = containers
	}
	return query, nil
}

func endOf(until string) (string, error) {
	if _, err := time.Parse(time.RFC3339Nano, until); err == nil {
		return until, nil
	}
	ago, err := time.ParseDuration(until)
	if err != nil {
		return "", fmt.Errorf("--until is a time like 2026-10-26T08:00:00Z or a while ago like 10m, not %q", until)
	}
	return time.Now().Add(-ago).UTC().Format(time.RFC3339), nil
}

type logReader struct {
	c        *cobra.Command
	home     cloud.Cloud
	region   cloud.Region
	signedIn *gateway.Gateway
}

func (r *logReader) stream(query url.Values, each func(gateway.Entry) error) (string, error) {
	if err := r.signIn(); err != nil {
		return "", err
	}
	return r.signedIn.Stream(r.c.Context(), query, each)
}

func (r *logReader) read(query url.Values) (gateway.Page, error) {
	if err := r.signIn(); err != nil {
		return gateway.Page{}, err
	}
	return r.signedIn.Read(r.c.Context(), query)
}

func (r *logReader) signIn() error {
	if r.signedIn != nil {
		return nil
	}
	g, err := sessionOf(r.c).gateway(r.c, r.home, r.region)
	if err != nil {
		return err
	}
	r.signedIn = &g
	return nil
}
