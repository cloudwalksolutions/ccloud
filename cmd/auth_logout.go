package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/cloudwalksolutions/ccloud/internal/cloud"
	"github.com/cloudwalksolutions/ccloud/internal/kubeconfig"
)

func authLogoutCmd(home cloud.Cloud) *cobra.Command {
	var accessTokens string
	logout := regionsCmd(home, &cobra.Command{
		Use:     "logout [--region <region>]",
		Short:   "Drop every sign-in ccloud holds, and its contexts in your kubeconfig",
		Example: "  ccloud auth logout",
	}, func(*cobra.Command) ([]cloud.Region, error) {
		return home.Regions, nil
	}, func(c *cobra.Command, region cloud.Region) error {
		signIns := []signIn{
			{fmt.Sprintf("Removed %s's Cloudflare Access tokens.", region.Name), func() (bool, error) {
				return removeAccessTokens(accessTokens, region)
			}},
			{fmt.Sprintf("Removed the %s context from your kubeconfig.", region.Context()), func() (bool, error) {
				return kubeconfig.Remove(kubeconfig.Path(), region.Context())
			}},
			{fmt.Sprintf("Stopped the tunnel to %s's cluster.", region.Name), func() (bool, error) {
				return stopClusterTunnel(region)
			}},
		}
		dropped, err := drop(c, signIns)
		if !dropped {
			fmt.Fprintf(c.ErrOrStderr(), "Nothing to sign out of in %s.\n", region.Name)
		}
		return err
	})
	signOutOfRegions := logout.RunE
	logout.RunE = func(c *cobra.Command, args []string) error {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		accessTokens = filepath.Join(userHome, ".cloudflared")
		err = signOutOfRegions(c, args)
		if err != nil || c.Flags().Changed("region") {
			return err
		}
		_, err = drop(c, []signIn{
			{fmt.Sprintf("Cleared kubelogin's token cache, which held your sign-in to %s.", home.Issuer), func() (bool, error) {
				err := run(c, "clearing kubelogin's token cache", "kubectl-oidc_login", "clean")
				return err == nil, err
			}},
			{"Revoked your Google application default credentials.", func() (bool, error) {
				return revokeGoogle(c)
			}},
		})
		return err
	}
	return logout
}

func revokeGoogle(c *cobra.Command) (bool, error) {
	if _, err := exec.LookPath("gcloud"); err != nil {
		return false, nil
	}
	if _, err := googleToken(c); err != nil {
		return false, nil
	}
	err := run(c, "revoking your Google credentials", "gcloud", "auth", "application-default", "revoke", "--quiet")
	return err == nil, err
}

func run(c *cobra.Command, doing, tool string, args ...string) error {
	var reason bytes.Buffer
	running := exec.CommandContext(c.Context(), tool, args...)
	running.Stderr = &reason
	if err := running.Run(); err != nil {
		return fmt.Errorf("%s failed: %s", doing, strings.TrimSpace(reason.String()))
	}
	return nil
}

type signIn struct {
	dropped string
	drop    func() (bool, error)
}

func drop(c *cobra.Command, signIns []signIn) (bool, error) {
	var any bool
	failures := make([]error, len(signIns))
	for i, held := range signIns {
		var had bool
		had, failures[i] = held.drop()
		if had {
			fmt.Fprintln(c.OutOrStdout(), held.dropped)
			any = true
		}
	}
	return any, errors.Join(failures...)
}

func stopClusterTunnel(region cloud.Region) (bool, error) {
	pidFile := clusterTunnel(region)
	pid, open := runningInBackground(pidFile)
	_ = os.Remove(pidFile)
	if !open {
		return false, nil
	}
	return true, syscall.Kill(pid, syscall.SIGTERM)
}

func clusterTunnel(region cloud.Region) string {
	cache, _ := os.UserCacheDir()
	return filepath.Join(cache, "ccloud", "tunnels", "cluster-"+region.Name+".pid")
}

func removeAccessTokens(dir string, region cloud.Region) (bool, error) {
	hosts := []string{region.Host}
	if gateway, err := url.Parse(region.Gateway); err == nil {
		hosts = append(hosts, gateway.Hostname())
	}
	var held []string
	for _, host := range hosts {
		tokens, _ := filepath.Glob(filepath.Join(dir, host+"-*-token*"))
		held = append(held, tokens...)
	}
	failures := make([]error, len(held))
	for i, token := range held {
		failures[i] = os.Remove(token)
	}
	return len(held) > 0, errors.Join(failures...)
}
