package cmd_test

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/cloudwalksolutions/ccloud/cmd"
	"github.com/cloudwalksolutions/ccloud/internal/cloud"
)

var _ = Describe("ccloud auth status", func() {
	var (
		bin       string
		home      cloud.Cloud
		out, errs *bytes.Buffer
	)

	run := func(args ...string) error {
		return cmd.Run(args, out, errs, home, "dev")
	}

	BeforeEach(func() {
		GinkgoT().Setenv("KUBECONFIG", filepath.Join(GinkgoT().TempDir(), ".kube", "config"))
		bin = signInTools()
		tool(bin, "kubectl", `echo "Username  dev@example.test"`)
		home = servedBy(&fakeGateway{paths: map[string]string{"/v1/me": `{"email":"dev@example.test"}`}}, &fakeGateway{})
		out, errs = &bytes.Buffer{}, &bytes.Buffer{}
	})

	It("names the tool it needs that this machine lacks", func() {
		Expect(os.Remove(filepath.Join(bin, "cloudflared"))).To(Succeed())

		err := run("auth", "status")

		Expect(err).To(MatchError(ContainSubstring("cloudflared is not on your PATH")))
		Expect(out.String()).To(BeEmpty())
	})

	It("refuses a region the cloud does not have, naming the ones it does", func() {
		err := run("auth", "status", "--region", "west9")

		Expect(err).To(MatchError(`no region "west9"; example has north1, south1`))
		Expect(out.String()).To(BeEmpty())
	})

	It("shows every sign-in you lack and how to get them, without opening a browser", func() {
		asked := filepath.Join(bin, "asked")
		tool(bin, "cloudflared", `echo "cloudflared $*" >> `+asked+`; exit 1`)
		tool(bin, "kubectl-oidc_login", `echo "kubectl-oidc_login $*" >> `+asked+`; exit 1`)
		tool(bin, "kubectl", `echo "kubectl $*" >> `+asked+`; exit 1`)

		err := run("auth", "status")

		Expect(err).To(MatchError("you are not signed in to everything; run ccloud auth login"))
		Expect(out.String()).To(Equal(
			"REGION  GATEWAY        CLUSTER        CONTEXT\n" +
				"north1  not signed in  not signed in  -\n" +
				"south1  not signed in  not signed in  -\n" +
				"\nGoogle: gcloud is not installed\n"))
		Expect(os.ReadFile(asked)).To(Equal([]byte(
			"kubectl-oidc_login get-token --oidc-issuer-url=https://issuer.example.test --oidc-client-id=client.example.test" +
				" --oidc-client-secret=public-desktop-secret --oidc-extra-scope=email --skip-open-browser --authentication-timeout-sec=1\n" +
				"cloudflared access token --app=" + home.Regions[0].Gateway + "\n" +
				"cloudflared access token --app=" + home.Regions[1].Gateway + "\n")))
	})

	It("says why a gateway you hold tokens for will not have you", func() {
		home = servedBy(&fakeGateway{refuse: http.StatusForbidden})

		err := run("auth", "status", "--region", "north1")

		Expect(err).To(MatchError("you are not signed in to everything; run ccloud auth login"))
		Expect(out.String()).To(HavePrefix(
			"REGION  GATEWAY  CLUSTER        CONTEXT\n" +
				"north1  failed   not signed in  -\n"))
		Expect(errs.String()).To(Equal("north1's gateway: the gateway answered 403 Forbidden: dev@example.test may not read logs in prod-acme\n"))
	})

	Context("after signing in to north1", func() {
		BeforeEach(func() {
			Expect(run("auth", "login", "--region", "north1")).To(Succeed())
			out.Reset()
			errs.Reset()
		})

		It("says why a cluster you have a context for will not have you", func() {
			tool(bin, "kubectl", `[ "$*" = "--context ccloud-north1 --request-timeout=5s auth whoami" ] && { echo "error: You must be logged in to the server (Unauthorized)" >&2; exit 1; }`)

			err := run("auth", "status", "--region", "north1")

			Expect(err).To(MatchError("you are not signed in to everything; run ccloud auth login"))
			Expect(out.String()).To(ContainSubstring(
				"REGION  GATEWAY    CLUSTER  CONTEXT\n" +
					"north1  signed in  failed   ccloud-north1\n"))
			Expect(errs.String()).To(Equal("north1's cluster: error: You must be logged in to the server (Unauthorized)\n"))
		})

		DescribeTable("leaves kubectl alone, since it would open a browser, once you have lost",
			func(lost string) {
				asked := filepath.Join(bin, "kubectl-asked")
				tool(bin, "kubectl", `: > `+asked)
				tool(bin, lost, `exit 1`)

				err := run("auth", "status", "--region", "north1")

				Expect(err).To(MatchError("you are not signed in to everything; run ccloud auth login"))
				Expect(out.String()).To(ContainSubstring("  not signed in  ccloud-north1\n"))
				Expect(asked).NotTo(BeAnExistingFile())
			},
			Entry("the cluster's Cloudflare Access token", "cloudflared"),
			Entry("your token from the cloud's issuer", "kubectl-oidc_login"),
		)

		It("says who you are when every sign-in works", func() {
			tool(bin, "gcloud", `[ "$*" = "auth application-default print-access-token" ] && echo adc-token`)

			Expect(run("auth", "status", "--region", "north1")).To(Succeed())

			Expect(out.String()).To(Equal(
				"Signed in as dev@example.test\n\n" +
					"REGION  GATEWAY    CLUSTER    CONTEXT\n" +
					"north1  signed in  signed in  ccloud-north1\n" +
					"\nGoogle: signed in\n"))
			Expect(errs.String()).To(BeEmpty())
		})

		It("counts a Google sign-in that no longer works as one you lack", func() {
			tool(bin, "gcloud", `exit 1`)

			err := run("auth", "status", "--region", "north1")

			Expect(err).To(MatchError("you are not signed in to everything; run ccloud auth login"))
			Expect(out.String()).To(HaveSuffix("\nGoogle: not signed in\n"))
		})
	})
})
