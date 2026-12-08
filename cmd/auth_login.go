package cmd

import (
	"fmt"
	"os/exec"

	"github.com/spf13/cobra"

	"github.com/cloudwalksolutions/ccloud/internal/cloud"
	"github.com/cloudwalksolutions/ccloud/internal/kubeconfig"
)

func authCmd(home cloud.Cloud) *cobra.Command {
	auth := &cobra.Command{
		Use:   "auth",
		Short: fmt.Sprintf("Sign in to everything ccloud reaches in the %s cloud", home.Name),
	}
	login := regionsCmd(home, &cobra.Command{
		Use:     "login [--region <region>]",
		Short:   "Sign in to every region's gateway and cluster, and to Google for secrets",
		Example: "  ccloud auth login",
	}, func(*cobra.Command) ([]cloud.Region, error) {
		return home.Regions, nil
	}, func(c *cobra.Command, region cloud.Region) error {
		if err := signInToGateway(c, home, region); err != nil {
			return err
		}
		entry := kubeconfig.Entry(home, region)
		if _, err := signInToCluster(c, region, entry); err != nil {
			return err
		}
		entry.CurrentContext = ""
		return kubeconfig.Merge(kubeconfig.Path(), entry)
	})
	signInToRegions := login.RunE
	login.RunE = func(c *cobra.Command, args []string) error {
		if err := canSignIn(home); err != nil {
			return err
		}
		if err := signInToRegions(c, args); err != nil {
			return err
		}
		return signInToGoogleForSecrets(c)
	}
	auth.AddCommand(login, authStatusCmd(home), authLogoutCmd(home))
	return auth
}

func signInToGoogleForSecrets(c *cobra.Command) error {
	if _, err := exec.LookPath("gcloud"); err != nil {
		_, err := fmt.Fprintln(c.ErrOrStderr(), "Skipped Google: gcloud is not on your PATH, and ccloud secrets needs it.")
		return err
	}
	_, err := googleToken(c)
	if err != nil {
		_, err = signInToGoogle(c, "for your apps' secrets", "ccloud secrets will ask you again")
	}
	return err
}

func signInToGateway(c *cobra.Command, home cloud.Cloud, region cloud.Region) error {
	done := step(c, fmt.Sprintf("Signing in to %s's gateway", region.Name))
	_, err := sessionOf(c).gateway(c, home, region)
	done(err, fmt.Sprintf("Signed in to %s's gateway", region.Name))
	return err
}

func canSignIn(home cloud.Cloud) error {
	if home.ClientID == "" {
		return fmt.Errorf("this ccloud was built without an OIDC client for the %s cloud; install a release build", home.Name)
	}
	for _, tool := range []string{"kubectl", "cloudflared", "kubectl-oidc_login"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("%s is not on your PATH; ccloud needs kubectl, cloudflared and kubelogin (kubectl-oidc_login)", tool)
		}
	}
	return nil
}
