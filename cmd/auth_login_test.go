package cmd_test

import (
	"bytes"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/cloudwalksolutions/ccloud/cmd"
	"github.com/cloudwalksolutions/ccloud/internal/cloud"
)

var _ = Describe("ccloud auth login", func() {
	var (
		kubeconfig string
		bin        string
		home       cloud.Cloud
		out, errs  *bytes.Buffer
	)

	run := func(args ...string) error {
		return cmd.Run(args, out, errs, home, "dev")
	}

	BeforeEach(func() {
		kubeconfig = filepath.Join(GinkgoT().TempDir(), ".kube", "config")
		GinkgoT().Setenv("KUBECONFIG", kubeconfig)
		bin = signInTools()
		tool(bin, "kubectl", `echo "Username  dev@example.test"`)
		home = servedBy(&fakeGateway{}, &fakeGateway{})
		out, errs = &bytes.Buffer{}, &bytes.Buffer{}
	})

	It("refuses to sign in from a build that carries no OIDC client for its cloud", func() {
		home.ClientID = ""

		err := run("auth", "login")

		Expect(err).To(MatchError("this ccloud was built without an OIDC client for the example cloud; install a release build"))
		Expect(kubeconfig).NotTo(BeAnExistingFile())
	})

	It("names the gateway it cannot reach, and adds nothing to your kubeconfig", func() {
		tool(bin, "cloudflared", `exit 1`)
		home.Regions[0].Gateway = "https://api.north1.invalid"

		err := run("auth", "login")

		Expect(err).To(MatchError(HavePrefix("can't reach api.north1.invalid: ")))
		Expect(errs.String()).To(Equal("Signing in to north1's gateway…\n"))
		Expect(kubeconfig).NotTo(BeAnExistingFile())
	})

	It("stops at the cluster that refuses you, saying why and adding nothing to your kubeconfig", func() {
		tool(bin, "kubectl", `echo "error: You must be logged in to the server (Unauthorized)" >&2; exit 1`)

		err := run("auth", "login")

		Expect(err).To(MatchError("signing in to north1 failed, so your kubeconfig is unchanged: error: You must be logged in to the server (Unauthorized)"))
		Expect(kubeconfig).NotTo(BeAnExistingFile())
	})

	It("skips Google when gcloud is not installed, saying what needs it", func() {
		Expect(run("auth", "login")).To(Succeed())

		Expect(errs.String()).To(Equal("Signing in to north1's gateway…\nSigning in to north1's cluster…\n" +
			"Signing in to south1's gateway…\nSigning in to south1's cluster…\n" +
			"Skipped Google: gcloud is not on your PATH, and ccloud secrets needs it.\n"))
		Expect(out.String()).To(BeEmpty())
	})

	It("says so when you do not finish signing in to Google", func() {
		tool(bin, "gcloud", `[ "$*" = "auth application-default login" ] && echo "Aborted by user." >&2; exit 1`)

		err := run("auth", "login", "--region", "north1")

		Expect(err).To(MatchError("signing in to Google failed, so ccloud secrets will ask you again"))
		Expect(errs.String()).To(HaveSuffix("Signing you in to Google for your apps' secrets…\nAborted by user.\n"))
	})

	It("leaves a Google sign-in that still works as it is", func() {
		tool(bin, "gcloud", `[ "$*" = "auth application-default print-access-token" ] && echo adc-token`)

		Expect(run("auth", "login", "--region", "north1")).To(Succeed())

		Expect(errs.String()).To(Equal("Signing in to north1's gateway…\nSigning in to north1's cluster…\n"))
	})

	It("adds every region to your kubeconfig, leaving kubectl on the context it was using", func() {
		Expect(os.MkdirAll(filepath.Dir(kubeconfig), 0o700)).To(Succeed())
		Expect(os.WriteFile(kubeconfig, []byte("apiVersion: v1\nkind: Config\ncurrent-context: work\ncontexts:\n- name: work\n  context: {cluster: work, user: work}\nclusters:\n- name: work\n  cluster: {server: https://work.example}\nusers:\n- name: work\n  user: {token: t}\n"), 0o600)).To(Succeed())

		Expect(run("auth", "login")).To(Succeed())

		cfg, err := clientcmd.LoadFromFile(kubeconfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.CurrentContext).To(Equal("work"))
		Expect(cfg.Contexts).To(And(HaveKey("work"), HaveKey("ccloud-north1"), HaveKey("ccloud-south1")))
	})
})
