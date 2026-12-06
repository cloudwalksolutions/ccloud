package cmd_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/cloudwalksolutions/ccloud/cmd"
)

var _ = Describe("ccloud workflow list", func() {
	var (
		out, errs *bytes.Buffer
		ci        *fakeCluster
	)

	run := func(args ...string) error {
		return cmd.Run(args, out, errs, example, "dev")
	}

	BeforeEach(func() {
		out, errs = &bytes.Buffer{}, &bytes.Buffer{}
		GinkgoT().Setenv("KUBECONFIG", filepath.Join(GinkgoT().TempDir(), "config"))
		ci = newFakeCluster()
	})

	It("asks which app's runs you want", func() {
		err := run("workflow", "list", "--region", "north1")

		Expect(err).To(MatchError(ContainSubstring("which app? ccloud workflow list --app <app>")))
	})

	It("sends you to sign in when you have not signed in to the region", func() {
		err := run("workflow", "list", "-a", "acme", "-r", "north1")

		Expect(err).To(MatchError(ContainSubstring("run ccloud clusters auth --region north1")))
	})

	It("sends you to sign in again when the region's context is damaged", func() {
		ci.signIn("north1")
		cfg, err := clientcmd.LoadFromFile(os.Getenv("KUBECONFIG"))
		Expect(err).NotTo(HaveOccurred())
		cfg.Clusters["ccloud-north1"].CertificateAuthorityData = []byte("not a certificate")
		Expect(clientcmd.WriteToFile(*cfg, os.Getenv("KUBECONFIG"))).To(Succeed())

		err = run("workflow", "list", "-a", "acme", "-r", "north1")

		Expect(err).To(MatchError(HavePrefix("your ccloud-north1 context is damaged; sign in again with ccloud clusters auth --region north1: ")))
	})

	It("says so when the cluster does not let you read the app's runs", func() {
		ci.forbid("ci-other")
		ci.signIn("north1")

		err := run("workflow", "list", "-a", "other", "-r", "north1")

		Expect(err).To(MatchError(`you may not read other's runs in north1 (ci-other)`))
		Expect(errs.String()).To(Equal("Reading other's runs in north1…\n"))
	})

	It("says there are none rather than printing an empty table", func() {
		ci.signIn("north1")

		Expect(run("workflow", "list", "-a", "acme", "-r", "north1")).To(Succeed())

		Expect(out.String()).To(Equal("No runs for acme in north1.\n"))
	})

	It("refuses an output it cannot write, before reading anything", func() {
		ci.signIn("north1")

		err := run("workflow", "list", "-a", "acme", "-r", "north1", "-o", "yaml")

		Expect(err).To(MatchError(`output is table or json, not "yaml"`))
		Expect(out.String()).To(BeEmpty())
		Expect(errs.String()).To(BeEmpty())
	})

	It("prints an empty JSON array when asked for JSON and there are no runs", func() {
		ci.signIn("north1")

		Expect(run("workflow", "list", "-a", "acme", "-r", "north1", "-o", "json")).To(Succeed())

		Expect(out.String()).To(Equal("[]\n"))
		Expect(errs.String()).To(Equal("Reading acme's runs in north1…\n"))
	})

	It("prints the newest runs as a JSON array, each with its app, region, flow, status, pull request, commit and times", func() {
		latest := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		unseen := ciRun("deploy-k8m3n", latest).flow("deploy").queued()
		delete(unseen["status"].(map[string]any), "phase")
		ci.workflows("ci-acme",
			ciRun("nightly-a1b2c", latest.Add(-50*time.Hour)).flow("nightly").finished("Succeeded", time.Minute),
			ciRun("api-tests-x7k2p", latest.Add(-time.Hour)).flow("api-tests").pr("105", "3f9a2c4e1d", "feat/a").finished("Failed", 2*time.Minute+3*time.Second),
			ciRun("build-images-q9w1z", latest.Add(-5*time.Minute)).flow("build-images").pr("105", "3f9a2c4e1d", "feat/a").running(),
			unseen,
		)
		ci.signIn("north1")

		Expect(run("workflow", "list", "-a", "acme", "-r", "north1", "-o", "json", "-L", "3")).To(Succeed())

		Expect(out.String()).To(MatchJSON(`[
			{"app": "acme", "region": "north1", "id": "deploy-k8m3n", "flow": "deploy", "status": "", "pr": "", "branch": "", "sha": "",
			 "createdAt": "2026-01-02T03:04:05Z"},
			{"app": "acme", "region": "north1", "id": "build-images-q9w1z", "flow": "build-images", "status": "running", "pr": "105", "branch": "feat/a", "sha": "3f9a2c4e1d",
			 "createdAt": "2026-01-02T02:59:05Z", "startedAt": "2026-01-02T02:59:05Z"},
			{"app": "acme", "region": "north1", "id": "api-tests-x7k2p", "flow": "api-tests", "status": "failed", "pr": "105", "branch": "feat/a", "sha": "3f9a2c4e1d",
			 "createdAt": "2026-01-02T02:04:05Z", "startedAt": "2026-01-02T02:04:05Z", "finishedAt": "2026-01-02T02:06:08Z"}
		]`))
	})

	It("says there are none when no run is for the branch you named", func() {
		ci.workflows("ci-acme", ciRun("api-tests-x7k2p", time.Now()).flow("api-tests").pr("105", "1111111", "feat/a"))
		ci.signIn("north1")

		Expect(run("workflow", "list", "-a", "acme", "-r", "north1", "--branch", "feat/b")).To(Succeed())

		Expect(out.String()).To(Equal("No runs for acme in north1.\n"))
	})

	It("lists the app's runs newest first, with their result, pull request, branch and timing", func() {
		now := time.Now().Truncate(time.Second)
		ci.workflows("ci-acme",
			ciRun("nightly-a1b2c", now.Add(-50*time.Hour)).flow("nightly").finished("Succeeded", time.Minute),
			ciRun("release-m4k2p", now.Add(-3*time.Hour)).flow("release").finished("Succeeded", 4*time.Minute+12*time.Second),
			ciRun("api-tests-x7k2p", now.Add(-time.Hour)).flow("api-tests").pr("105", "3f9a2c4e1d", "feat/BOAT-105/search").finished("Failed", 2*time.Minute+3*time.Second),
			ciRun("build-images-q9w1z", now.Add(-5*time.Minute)).flow("build-images").pr("105", "3f9a2c4e1d", "feat/BOAT-105/search").running(),
			ciRun("deploy-k8m3n", now.Add(-10*time.Second)).flow("deploy").queued(),
		)
		ci.signIn("north1")

		Expect(run("workflow", "list", "-a", "acme", "-r", "north1")).To(Succeed())

		Expect(lines(out)).To(HaveExactElements(
			MatchRegexp(`^STATUS\s+FLOW\s+PR\s+BRANCH\s+SHA\s+ID\s+ELAPSED\s+AGE$`),
			MatchRegexp(`^\*\s+deploy\s+deploy-k8m3n\s+0s\s+just now$`),
			MatchRegexp(`^\*\s+build-images\s+#105\s+feat/BOAT-105/search\s+3f9a2c4\s+build-images-q9w1z\s+5m\ds\s+5m ago$`),
			MatchRegexp(`^X\s+api-tests\s+#105\s+feat/BOAT-105/search\s+3f9a2c4\s+api-tests-x7k2p\s+2m3s\s+1h ago$`),
			MatchRegexp(`^✓\s+release\s+release-m4k2p\s+4m12s\s+3h ago$`),
			MatchRegexp(`^✓\s+nightly\s+nightly-a1b2c\s+1m0s\s+2d ago$`),
		))
	})

	It("colors each result when asked to, keeping the columns aligned", func() {
		GinkgoT().Setenv("CLICOLOR_FORCE", "1")
		ci.workflows("ci-acme", ciRun("api-tests-x7k2p", time.Now().Add(-time.Hour)).flow("api-tests").finished("Failed", time.Minute))
		ci.signIn("north1")

		Expect(run("workflow", "list", "-a", "acme", "-r", "north1")).To(Succeed())

		Expect(out.String()).To(ContainSubstring("\x1b[31mX\x1b[0m"))
		lines := strings.Split(plain(out.String()), "\n")
		Expect(column(lines[1], "api-tests")).To(Equal(column(lines[0], "FLOW")))
	})

	It("narrows to one flow, pull request and branch, and to the newest few", func() {
		now := time.Now()
		ci.workflows("ci-acme",
			ciRun("api-tests-rebased", now.Add(-time.Minute)).flow("api-tests").pr("105", "4444444", "feat/c").finished("Succeeded", time.Minute),
			ciRun("api-tests-old", now.Add(-3*time.Hour)).flow("api-tests").pr("105", "1111111", "feat/a").finished("Failed", time.Minute),
			ciRun("api-tests-new", now.Add(-2*time.Hour)).flow("api-tests").pr("105", "2222222", "feat/a").finished("Succeeded", time.Minute),
			ciRun("web-tests-new", now.Add(-time.Hour)).flow("web-tests").pr("105", "2222222", "feat/a").finished("Succeeded", time.Minute),
			ciRun("api-tests-other", now.Add(-time.Hour)).flow("api-tests").pr("106", "3333333", "feat/b").finished("Succeeded", time.Minute),
		)
		ci.signIn("north1")

		Expect(run("workflow", "list", "-a", "acme", "-r", "north1", "--flow", "api-tests", "--pr", "105", "--branch", "feat/a", "-L", "1")).To(Succeed())

		Expect(lines(out)).To(HaveExactElements(HavePrefix("STATUS"), ContainSubstring("api-tests-new")))
	})
})
