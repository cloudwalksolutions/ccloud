package cmd_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/cloudwalksolutions/ccloud/cmd"
	"github.com/cloudwalksolutions/ccloud/internal/cloud"
)

var _ = Describe("ccloud auth logout", func() {
	var (
		bin, tokens, kubeconfig string
		home                    cloud.Cloud
		out, errs               *bytes.Buffer
	)

	run := func(args ...string) error {
		return cmd.Run(args, out, errs, home, "dev")
	}

	token := func(name string) string {
		GinkgoHelper()
		path := filepath.Join(tokens, name)
		Expect(os.WriteFile(path, []byte("jwt"), 0o600)).To(Succeed())
		return path
	}

	BeforeEach(func() {
		userHome := GinkgoT().TempDir()
		GinkgoT().Setenv("HOME", userHome)
		GinkgoT().Setenv("XDG_CACHE_HOME", GinkgoT().TempDir())
		tokens = filepath.Join(userHome, ".cloudflared")
		Expect(os.MkdirAll(tokens, 0o700)).To(Succeed())
		kubeconfig = filepath.Join(userHome, ".kube", "config")
		GinkgoT().Setenv("KUBECONFIG", kubeconfig)
		bin = signInTools()
		tool(bin, "kubectl", `echo "Username  dev@example.test"`)
		home = example
		home.Regions = append([]cloud.Region{}, example.Regions...)
		home.Regions[0].Gateway = "https://api.north1.example.test"
		home.Regions[1].Gateway = "https://api.south1.example.test"
		out, errs = &bytes.Buffer{}, &bytes.Buffer{}
	})

	It("says why when it cannot tell where your home directory is", func() {
		GinkgoT().Setenv("HOME", "")

		err := run("auth", "logout", "--region", "north1")

		Expect(err).To(MatchError(ContainSubstring("$HOME")))
	})

	It("says so, and changes nothing, when you were not signed in to the region", func() {
		theirs := token("api.elsewhere.example.test-abc123-token")

		Expect(run("auth", "logout", "--region", "north1")).To(Succeed())

		Expect(errs.String()).To(Equal("Nothing to sign out of in north1.\n"))
		Expect(out.String()).To(BeEmpty())
		Expect(theirs).To(BeAnExistingFile())
		Expect(kubeconfig).NotTo(BeAnExistingFile())
	})

	It("removes the region's Cloudflare Access tokens, for its gateway and its cluster, and no other", func() {
		gone := []string{
			token("api.north1.example.test-abc123-token"),
			token("api.north1.example.test-abc123-token.url"),
			token("k8s.north1.example.test-def456-token"),
		}
		kept := []string{
			token("api.south1.example.test-abc123-token"),
			token("example.cloudflareaccess.test-org-token"),
		}

		Expect(run("auth", "logout", "--region", "north1")).To(Succeed())

		Expect(out.String()).To(Equal("Removed north1's Cloudflare Access tokens.\n"))
		Expect(errs.String()).To(BeEmpty())
		for _, path := range gone {
			Expect(path).NotTo(BeAnExistingFile())
		}
		for _, path := range kept {
			Expect(path).To(BeAnExistingFile())
		}
	})

	It("removes the region's context, cluster and user from your kubeconfig, leaving kubectl on no context when it was that one", func() {
		Expect(run("auth", "login")).To(Succeed())
		Expect(run("clusters", "set-context", "--region", "north1")).To(Succeed())
		out.Reset()

		Expect(run("auth", "logout", "--region", "north1")).To(Succeed())

		Expect(out.String()).To(Equal("Removed the ccloud-north1 context from your kubeconfig.\n"))
		cfg, err := clientcmd.LoadFromFile(kubeconfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.CurrentContext).To(BeEmpty())
		Expect(cfg.Contexts).To(And(HaveLen(1), HaveKey("ccloud-south1")))
		Expect(cfg.Clusters).To(And(HaveLen(1), HaveKey("ccloud-south1")))
		Expect(cfg.AuthInfos).To(And(HaveLen(1), HaveKey("ccloud-south1")))
	})

	It("stops the tunnel kubectl opened to the region's cluster", func() {
		tunnel := exec.Command("/bin/sleep", "30")
		Expect(tunnel.Start()).To(Succeed())
		stopped := make(chan error, 1)
		go func() { stopped <- tunnel.Wait() }()
		DeferCleanup(func() { _ = tunnel.Process.Kill() })
		cache, err := os.UserCacheDir()
		Expect(err).NotTo(HaveOccurred())
		Expect(os.MkdirAll(filepath.Join(cache, "ccloud", "tunnels"), 0o700)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(cache, "ccloud", "tunnels", "cluster-north1.pid"), []byte(strconv.Itoa(tunnel.Process.Pid)), 0o600)).To(Succeed())

		Expect(run("auth", "logout", "--region", "north1")).To(Succeed())

		Expect(out.String()).To(Equal("Stopped the tunnel to north1's cluster.\n"))
		Eventually(stopped).Should(Receive(MatchError("signal: terminated")))
	})

	It("says why when kubelogin cannot clear its token cache", func() {
		tool(bin, "kubectl-oidc_login", `echo "error: could not delete the token cache" >&2; exit 1`)

		err := run("auth", "logout")

		Expect(err).To(MatchError("clearing kubelogin's token cache failed: error: could not delete the token cache"))
		Expect(out.String()).To(BeEmpty())
	})

	It("clears your sign-in to the cloud's issuer and to Google when no region is named", func() {
		asked := filepath.Join(bin, "asked")
		tool(bin, "kubectl-oidc_login", `echo "kubectl-oidc_login $*" >> `+asked)
		tool(bin, "gcloud", `echo "gcloud $*" >> `+asked+`; echo adc-token`)

		Expect(run("auth", "logout")).To(Succeed())

		Expect(out.String()).To(Equal("Cleared kubelogin's token cache, which held your sign-in to https://issuer.example.test.\n" +
			"Revoked your Google application default credentials.\n"))
		Expect(errs.String()).To(Equal("Nothing to sign out of in north1.\nNothing to sign out of in south1.\n"))
		Expect(os.ReadFile(asked)).To(Equal([]byte("kubectl-oidc_login clean\n" +
			"gcloud auth application-default print-access-token\n" +
			"gcloud auth application-default revoke --quiet\n")))
	})

	It("leaves Google alone when you hold no credentials there to revoke", func() {
		revoked := filepath.Join(bin, "revoked")
		tool(bin, "gcloud", `[ "$3" = "revoke" ] && : > `+revoked+`; exit 1`)

		Expect(run("auth", "logout")).To(Succeed())

		Expect(out.String()).To(Equal("Cleared kubelogin's token cache, which held your sign-in to https://issuer.example.test.\n"))
		Expect(revoked).NotTo(BeAnExistingFile())
	})

	It("says why when Google will not revoke your credentials", func() {
		tool(bin, "gcloud", `[ "$3" = "revoke" ] && { echo "ERROR: could not reach oauth2.googleapis.com" >&2; exit 1; }; echo adc-token`)

		err := run("auth", "logout")

		Expect(err).To(MatchError("revoking your Google credentials failed: ERROR: could not reach oauth2.googleapis.com"))
	})
})
