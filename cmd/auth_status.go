package cmd

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	"github.com/cloudwalksolutions/ccloud/internal/cloud"
	"github.com/cloudwalksolutions/ccloud/internal/gateway"
	"github.com/cloudwalksolutions/ccloud/internal/kubeconfig"
)

const (
	signedIn      = "signed in"
	notSignedIn   = "not signed in"
	gcloudMissing = "gcloud is not installed"
)

func authStatusCmd(home cloud.Cloud) *cobra.Command {
	var (
		id, who string
		regions *table
		lacking bool
	)
	status := regionsCmd(home, &cobra.Command{
		Use:     "status [--region <region>]",
		Short:   "Show which of ccloud's sign-ins still work, without opening a browser",
		Example: "  ccloud auth status",
	}, func(*cobra.Command) ([]cloud.Region, error) {
		return home.Regions, nil
	}, func(c *cobra.Command, region cloud.Region) error {
		atGateway, caller := gatewaySignIn(c, home, region, id)
		who = cmp.Or(who, caller.Email)
		atCluster, context := clusterSignIn(c, region, id)
		lacking = lacking || atGateway != signedIn || atCluster != signedIn
		regions.row(region.Name, atGateway, atCluster, context)
		return nil
	})
	checkRegions := status.RunE
	status.RunE = func(c *cobra.Command, args []string) error {
		if err := canSignIn(home); err != nil {
			return err
		}
		id = cachedIDToken(c, home)
		regions = newTable(c.OutOrStdout(), "REGION", "GATEWAY", "CLUSTER", "CONTEXT")
		if err := checkRegions(c, args); err != nil {
			return err
		}
		if who != "" {
			fmt.Fprintf(c.OutOrStdout(), "Signed in as %s\n\n", who)
		}
		atGoogle := googleSignIn(c)
		fmt.Fprintf(c.OutOrStdout(), "%s\nGoogle: %s\n", regions, atGoogle)
		if lacking || atGoogle == notSignedIn {
			return errors.New("you are not signed in to everything; run ccloud auth login")
		}
		return nil
	}
	return status
}

func cachedIDToken(c *cobra.Command, home cloud.Cloud) string {
	return oidcToken(c, home, io.Discard, "--skip-open-browser", "--authentication-timeout-sec=1")
}

func gatewaySignIn(c *cobra.Command, home cloud.Cloud, region cloud.Region, id string) (string, gateway.Caller) {
	var caller gateway.Caller
	access, _ := accessToken(c, region.Gateway)
	if access == "" || id == "" {
		return notSignedIn, caller
	}
	address, err := url.Parse(region.Gateway)
	if err == nil {
		caller, err = gateway.Gateway{URL: address, AccessToken: access, IDToken: id, Timeout: home.GatewayTimeout}.Me(c.Context())
	}
	return working(c, err, region.Name+"'s gateway"), caller
}

func googleSignIn(c *cobra.Command) string {
	if _, err := exec.LookPath("gcloud"); err != nil {
		return gcloudMissing
	}
	if _, err := googleToken(c); err != nil {
		return notSignedIn
	}
	return signedIn
}

func clusterSignIn(c *cobra.Command, region cloud.Region, id string) (string, string) {
	if _, err := kubeconfig.REST(kubeconfig.Path(), region.Context()); err != nil {
		return notSignedIn, "-"
	}
	access, _ := accessToken(c, "https://"+region.Host)
	if access == "" || id == "" {
		return notSignedIn, region.Context()
	}
	var reason bytes.Buffer
	whoami := exec.CommandContext(c.Context(), "kubectl", "--context", region.Context(), "--request-timeout=5s", "auth", "whoami")
	whoami.Stderr = &reason
	err := whoami.Run()
	if err != nil {
		err = errors.New(strings.TrimSpace(reason.String()))
	}
	return working(c, err, region.Name+"'s cluster"), region.Context()
}

func working(c *cobra.Command, err error, what string) string {
	if err != nil {
		fmt.Fprintf(c.ErrOrStderr(), "%s: %v\n", what, err)
		return "failed"
	}
	return signedIn
}
