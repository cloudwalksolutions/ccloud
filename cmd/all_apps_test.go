package cmd_test

import (
	"bytes"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/cloudwalksolutions/ccloud/cmd"
	"github.com/cloudwalksolutions/ccloud/internal/cloud"
)

var _ = Describe("ccloud -A", func() {
	var (
		out, errs    *bytes.Buffer
		north, south *fakeGateway
		home         cloud.Cloud
	)

	run := func(args ...string) error {
		return cmd.Run(args, out, errs, home, "dev")
	}

	BeforeEach(func() {
		out, errs = &bytes.Buffer{}, &bytes.Buffer{}
		north, south = &fakeGateway{}, &fakeGateway{}
		home = servedBy(north, south)
		signInTools()
	})

	Describe("app", func() {
		It("refuses to read every app and one app at once", func() {
			err := run("app", "-A", "-a", "acme")

			Expect(err).To(MatchError("-A reads every app you may read; leave out --app, or leave out -A to read acme alone"))
			Expect(out.String()).To(BeEmpty())
		})

		It("fails when no region says which apps you may read, naming why each did not", func() {
			north.refuse, south.refuse = http.StatusBadGateway, http.StatusForbidden

			err := run("app", "-A")

			Expect(err).To(MatchError("no region said which apps you may read"))
			Expect(errs.String()).To(ContainSubstring("Skipped north1: the gateway answered 502 Bad Gateway: "))
			Expect(errs.String()).To(ContainSubstring("Skipped south1: the gateway answered 403 Forbidden: "))
		})

		It("says so when you may read no app at all", func() {
			Expect(run("app", "-A")).To(Succeed())

			Expect(out.String()).To(Equal("You may read no app in any region.\n"))
		})

		It("lists the apps of the regions that answered, and names the region that did not", func() {
			north.apps = `{"apps":[{"name":"acme","repo":"acme-co/acme","kind":"app","tenant":"acme-co","environments":[{"name":"ci","namespace":"ci-acme"}]}]}`
			south.refuse = http.StatusBadGateway

			Expect(run("app", "-A")).To(Succeed())

			Expect(lines(out)).To(HaveExactElements(
				MatchRegexp(`^APP\s+KIND\s+TENANT\s+REPO\s+REGIONS\s+ENVIRONMENTS$`),
				MatchRegexp(`^acme\s+app\s+acme-co\s+acme-co/acme\s+north1\s+ci$`),
			))
			Expect(errs.String()).To(ContainSubstring("Skipped south1: the gateway answered 502 Bad Gateway: "))
		})

		It("lists each app once, by name, with every region hosting it and its environments prod first", func() {
			north.apps = `{"apps":[
				{"name":"gateway","repo":"cw/gateway","kind":"platform","environments":[{"name":"prod","namespace":"prod-gateway"}]},
				{"name":"acme","repo":"acme-co/acme","kind":"app","tenant":"acme-co","environments":[
					{"name":"boat-105","namespace":"boat-105-acme"},{"name":"ci","namespace":"ci-acme"},{"name":"stage","namespace":"stage-acme"}]}]}`
			south.apps = `{"apps":[
				{"name":"boats","repo":"boats/site","kind":"website","tenant":"boats","environments":[{"name":"prod","namespace":"prod-boats"}]},
				{"name":"acme","repo":"acme-co/acme","kind":"app","tenant":"acme-co","environments":[{"name":"prod","namespace":"prod-acme"}]}]}`

			Expect(run("app", "-A")).To(Succeed())

			Expect(lines(out)).To(HaveExactElements(
				MatchRegexp(`^APP\s+KIND\s+TENANT\s+REPO\s+REGIONS\s+ENVIRONMENTS$`),
				MatchRegexp(`^acme\s+app\s+acme-co\s+acme-co/acme\s+north1, south1\s+prod, stage, ci, boat-105$`),
				MatchRegexp(`^boats\s+website\s+boats\s+boats/site\s+south1\s+prod$`),
				MatchRegexp(`^gateway\s+platform\s+cw/gateway\s+north1\s+prod$`),
			))
			Expect(errs.String()).To(Equal("Asking which apps you may read…\n"))
		})

		It("asks only the region named", func() {
			south.apps = `{"apps":[{"name":"boats","repo":"boats/site","kind":"website","tenant":"boats","environments":[{"name":"prod","namespace":"prod-boats"}]}]}`

			Expect(run("app", "-A", "-r", "south1")).To(Succeed())

			Expect(north.asked).To(BeEmpty())
			Expect(lines(out)).To(HaveExactElements(HavePrefix("APP"), HavePrefix("boats")))
		})

		It("refuses a region the cloud does not have", func() {
			Expect(run("app", "-A", "-r", "west9")).To(MatchError(HavePrefix(`no region "west9"`)))
		})
	})

	Describe("app --summary", func() {
		It("says so when no app you may read runs CI", func() {
			south.apps = `{"apps":[{"name":"boats","kind":"website","environments":[{"name":"prod","namespace":"prod-boats"}]}]}`

			Expect(run("app", "--summary", "-A")).To(Succeed())

			Expect(out.String()).To(Equal("No app you may read runs CI.\n"))
		})

		It("sums up the apps it could, and names the app it could not", func() {
			north.apps = `{"apps":[
				{"name":"acme","environments":[{"name":"ci","namespace":"ci-acme"}]},
				{"name":"boats","environments":[{"name":"ci","namespace":"ci-boats"}]}]}`
			north.paths = map[string]string{"/v1/apps/acme/summary": `{"pulls":[],"flow":{},"delivery":{},"ci":[]}`, "/v1/apps/boats/summary": `not a summary`}

			Expect(run("app", "--summary", "-A")).To(Succeed())

			Expect(lines(out)).To(ContainElement(HavePrefix("acme")))
			Expect(lines(out)).NotTo(ContainElement(HavePrefix("boats")))
			Expect(errs.String()).To(ContainSubstring("Skipped boats: asking north1 for boats's summary: the gateway answered something other than a summary"))
		})

		It("gives one row per app running CI, from the region running it, over the weeks asked", func() {
			north.apps = `{"apps":[
				{"name":"acme","environments":[{"name":"ci","namespace":"ci-acme"}]},
				{"name":"boats","environments":[{"name":"prod","namespace":"prod-boats"}]}]}`
			south.apps = `{"apps":[{"name":"boats","environments":[{"name":"ci","namespace":"ci-boats"}]}]}`
			north.paths = map[string]string{"/v1/apps/acme/summary": `{"pulls":[
				{"number":105,"checks":[{"flow":"api-tests","status":"Succeeded"},{"flow":"web-tests","status":"Failed"}]},
				{"number":106,"checks":[{"flow":"api-tests","status":"Running"}]}],
				"flow":{"merged":2,"openToMergeHours":12},"delivery":{"deploys":1,"mergeToProdHours":1.5},
				"ci":[{"flow":"api-tests","runs":3,"firstTryPassRate":0.6666666667},{"flow":"web-tests","runs":1,"firstTryPassRate":1}]}`}
			south.paths = map[string]string{"/v1/apps/boats/summary": `{"pulls":[],"flow":{},"delivery":{},"ci":[]}`}

			Expect(run("app", "--summary", "-A", "--weeks", "2")).To(Succeed())

			Expect(lines(out)).To(HaveExactElements(
				MatchRegexp(`^APP\s+OPEN PRS\s+FAILING\s+MERGED\s+OPEN→MERGE\s+PROD DEPLOYS\s+MERGE→PROD\s+CI FIRST TRY$`),
				MatchRegexp(`^acme\s+2\s+1\s+2\s+12h\s+1\s+1.5h\s+75%$`),
				MatchRegexp(`^boats\s+0\s+0\s+0\s+0h\s+0\s+0h\s+—$`),
				"",
				"Last 2 weeks.",
			))
			Expect(north.asked[1].URL.Query().Get("weeks")).To(Equal("2"))
			Expect(south.asked[1].URL.Path).To(Equal("/v1/apps/boats/summary"))
		})
	})

	Describe("workflow list", func() {
		var ci *fakeCluster

		BeforeEach(func() {
			GinkgoT().Setenv("KUBECONFIG", filepath.Join(GinkgoT().TempDir(), "config"))
			ci = newFakeCluster()
			north.apps = `{"apps":[
				{"name":"acme","environments":[{"name":"ci","namespace":"ci-acme"}]},
				{"name":"boats","environments":[{"name":"ci","namespace":"ci-boats"}]},
				{"name":"site","environments":[{"name":"prod","namespace":"prod-site"}]}]}`
		})

		It("says so when no app you may read has runs", func() {
			ci.signIn("north1")

			Expect(run("workflow", "list", "-A")).To(Succeed())

			Expect(out.String()).To(Equal("No runs for any app you may read.\n"))
		})

		It("names once a region you have not signed in to, and lists the runs of the others", func() {
			south.apps = `{"apps":[
				{"name":"cargo","environments":[{"name":"ci","namespace":"ci-cargo"}]},
				{"name":"docks","environments":[{"name":"ci","namespace":"ci-docks"}]}]}`
			ci.workflows("ci-acme", ciRun("api-tests-x7k2p", time.Now()).flow("api-tests"))
			ci.signIn("north1")

			Expect(run("workflow", "list", "-A")).To(Succeed())

			Expect(lines(out)).To(HaveExactElements(HavePrefix("STATUS"), ContainSubstring("api-tests-x7k2p")))
			Expect(strings.Count(errs.String(), "Skipped")).To(Equal(1))
			Expect(errs.String()).To(ContainSubstring("Skipped south1: you have not signed in to south1 yet; run ccloud clusters auth --region south1\n"))
		})

		It("names an app whose runs you may not read", func() {
			ci.forbid("ci-boats")
			ci.signIn("north1")

			Expect(run("workflow", "list", "-A", "-r", "north1")).To(Succeed())

			Expect(errs.String()).To(ContainSubstring("Skipped boats: you may not read boats's runs in north1 (ci-boats)\n"))
		})

		It("lists every app's runs in one table, newest first, naming each run's app", func() {
			now := time.Now().Truncate(time.Second)
			ci.workflows("ci-acme",
				ciRun("release-m4k2p", now.Add(-3*time.Hour)).flow("release").finished("Succeeded", 4*time.Minute),
				ciRun("build-images-q9w1z", now.Add(-5*time.Minute)).flow("build-images").pr("105", "3f9a2c4e1d", "feat/search").running())
			ci.workflows("ci-boats",
				ciRun("api-tests-k2m8p", now.Add(-20*time.Minute)).flow("api-tests").pr("12", "91ab3d0aa", "fix/login").finished("Failed", 2*time.Minute+3*time.Second))
			ci.signIn("north1")

			Expect(run("workflow", "list", "-A")).To(Succeed())

			Expect(lines(out)).To(HaveExactElements(
				MatchRegexp(`^STATUS\s+APP\s+FLOW\s+PR\s+BRANCH\s+SHA\s+ID\s+ELAPSED\s+AGE$`),
				MatchRegexp(`^\*\s+acme\s+build-images\s+#105\s+feat/search\s+3f9a2c4\s+build-images-q9w1z\s+5m\ds\s+5m ago$`),
				MatchRegexp(`^X\s+boats\s+api-tests\s+#12\s+fix/login\s+91ab3d0\s+api-tests-k2m8p\s+2m3s\s+20m ago$`),
				MatchRegexp(`^✓\s+acme\s+release\s+release-m4k2p\s+4m0s\s+3h ago$`),
			))
		})

		It("narrows every app's runs to one flow and pull request, and to the newest few of them all", func() {
			now := time.Now()
			ci.workflows("ci-acme",
				ciRun("api-tests-old", now.Add(-3*time.Hour)).flow("api-tests").pr("12", "1111111", "feat/a").finished("Failed", time.Minute),
				ciRun("web-tests-new", now.Add(-time.Minute)).flow("web-tests").pr("12", "2222222", "feat/a").finished("Succeeded", time.Minute))
			ci.workflows("ci-boats",
				ciRun("api-tests-new", now.Add(-time.Hour)).flow("api-tests").pr("12", "3333333", "fix/b").finished("Succeeded", time.Minute),
				ciRun("api-tests-other", now.Add(-2*time.Minute)).flow("api-tests").pr("13", "4444444", "fix/c").finished("Succeeded", time.Minute))
			ci.signIn("north1")

			Expect(run("workflow", "list", "-A", "--flow", "api-tests", "--pr", "12", "-L", "1")).To(Succeed())

			Expect(lines(out)).To(HaveExactElements(HavePrefix("STATUS"), ContainSubstring("api-tests-new")))
		})
	})

	Describe("top", func() {
		It("leaves each container to ccloud top -a <app>", func() {
			Expect(run("top", "-A", "-v")).To(MatchError("-A shows each app's environments, not its containers; ccloud top -a <app> -v shows one app's"))
			Expect(out.String()).To(BeEmpty())
		})

		It("says so when no app you may read has the environment asked for", func() {
			north.apps = `{"apps":[{"name":"acme","environments":[{"name":"ci","namespace":"ci-acme"}]}]}`

			Expect(run("top", "-A", "-e", "prod")).To(Succeed())

			Expect(out.String()).To(Equal("No app you may read has a prod environment.\n"))
		})

		It("says so when you may read no app at all", func() {
			Expect(run("top", "-A")).To(Succeed())

			Expect(out.String()).To(Equal("You may read no app in any region.\n"))
		})

		It("shows the apps it could read, and names the app it could not", func() {
			north.apps = `{"apps":[
				{"name":"acme","environments":[{"name":"prod","namespace":"prod-acme"}]},
				{"name":"boats","environments":[{"name":"prod","namespace":"prod-boats"}]}]}`
			north.paths = map[string]string{"/v1/apps/acme/resources": prod, "/v1/apps/boats/resources": "not resources"}

			Expect(run("top", "-A")).To(Succeed())

			Expect(lines(out)).To(ContainElement(HavePrefix("acme")))
			Expect(lines(out)).NotTo(ContainElement(HavePrefix("boats")))
			Expect(errs.String()).To(ContainSubstring("Skipped boats: asking north1 what boats uses: the gateway answered something other than resources"))
		})

		It("shows each app with its environments beneath, counting what is flagged rather than naming it", func() {
			north.apps = `{"apps":[
				{"name":"boats","environments":[{"name":"ci","namespace":"ci-boats"}]},
				{"name":"acme","environments":[{"name":"ci","namespace":"ci-acme"}]}]}`
			south.apps = `{"apps":[{"name":"acme","environments":[{"name":"prod","namespace":"prod-acme"}]}]}`
			runner := `{"environments":[{"name":"ci","namespace":"ci-%s","nodes":[],"containers":[{"pod":"runner","container":"main","node":"node05",
				"cpu":{"used":0.1,"request":0.2},"memory":{"used":104857600,"limit":209715200},"restarts":0,"oomKills":0}]}]}`
			north.paths = map[string]string{
				"/v1/apps/acme/resources":  fmt.Sprintf(runner, "acme"),
				"/v1/apps/boats/resources": fmt.Sprintf(runner, "boats"),
			}
			south.paths = map[string]string{"/v1/apps/acme/resources": prod}

			Expect(run("top", "-A")).To(Succeed())

			Expect(lines(out)).To(HaveExactElements(
				MatchRegexp(`^APP · ENV\s+PODS\s+CPU\s+%REQ\s+%LIM\s+MEM\s+%REQ\s+%LIM\s+ISSUES$`),
				MatchRegexp(`^acme\s+3\s+460m\s+100%\s+100%\s+553Mi\s+—\s+43%\s+3 flagged$`),
				MatchRegexp(`^  prod · south1\s+2\s+360m\s+138%\s+100%\s+453Mi\s+—\s+42%\s+3 flagged$`),
				MatchRegexp(`^  ci · north1\s+1\s+100m\s+50%\s+—\s+100Mi\s+—\s+50%$`),
				MatchRegexp(`^boats\s+1\s+100m\s+50%\s+—\s+100Mi\s+—\s+50%$`),
				MatchRegexp(`^  ci\s+1\s+100m\s+50%\s+—\s+100Mi\s+—\s+50%$`),
			))
		})

		It("on a terminal, colors what is flagged by the worst of it, draws the tree and says where the detail is", func() {
			GinkgoT().Setenv("CLICOLOR_FORCE", "1")
			south.apps = `{"apps":[{"name":"acme","environments":[{"name":"prod","namespace":"prod-acme"}]}]}`
			south.paths = map[string]string{"/v1/apps/acme/resources": prod}

			Expect(run("top", "-A")).To(Succeed())

			Expect(out.String()).To(ContainSubstring("\x1b[31m3 flagged\x1b[0m"))
			Expect(lines(out)[2]).To(HavePrefix("└─ prod"))
			Expect(plain(out.String())).To(HaveSuffix("memory: yellow ≥75% of its limit, red ≥90% · dim: no limit set · ccloud top -a <app> shows an app's workloads\n"))
		})

		It("narrows every app to one environment, asking only the regions hosting it", func() {
			north.apps = `{"apps":[
				{"name":"acme","environments":[{"name":"ci","namespace":"ci-acme"}]},
				{"name":"boats","environments":[{"name":"ci","namespace":"ci-boats"}]}]}`
			south.apps = `{"apps":[{"name":"acme","environments":[{"name":"prod","namespace":"prod-acme"}]}]}`
			south.paths = map[string]string{"/v1/apps/acme/resources": prod}

			Expect(run("top", "-A", "-e", "prod")).To(Succeed())

			Expect(north.asked).To(HaveLen(1))
			Expect(south.asked[1].URL.Query().Get("env")).To(Equal("prod"))
			Expect(lines(out)).To(HaveExactElements(HavePrefix("APP"), HavePrefix("acme"), HavePrefix("  prod")))
		})
	})

	Describe("net", func() {
		It("says so when no app you may read has the environment asked for", func() {
			north.apps = `{"apps":[{"name":"acme","environments":[{"name":"ci","namespace":"ci-acme"}]}]}`

			Expect(run("net", "-A", "-e", "prod")).To(Succeed())

			Expect(out.String()).To(Equal("No app you may read has a prod environment.\n"))
		})

		It("shows the apps it could read, and names the app it could not", func() {
			north.apps = `{"apps":[
				{"name":"acme","environments":[{"name":"prod","namespace":"prod-acme"}]},
				{"name":"boats","environments":[{"name":"prod","namespace":"prod-boats"}]}]}`
			north.paths = map[string]string{"/v1/apps/acme/network": `{"environments":[{"name":"prod"}]}`, "/v1/apps/boats/network": "not traffic"}

			Expect(run("net", "-A")).To(Succeed())

			Expect(lines(out)).To(ContainElement(HavePrefix("acme")))
			Expect(lines(out)).NotTo(ContainElement(HavePrefix("boats")))
			Expect(errs.String()).To(ContainSubstring("Skipped boats: asking north1 about boats's traffic: the gateway answered something other than network traffic"))
		})

		It("sums up every app's environments, prod first within each app, across the regions hosting it", func() {
			north.apps = `{"apps":[
				{"name":"acme","environments":[{"name":"ci","namespace":"ci-acme"},{"name":"stage","namespace":"stage-acme"}]},
				{"name":"boats","environments":[{"name":"prod","namespace":"prod-boats"}]}]}`
			south.apps = `{"apps":[{"name":"acme","environments":[{"name":"prod","namespace":"prod-acme"}]}]}`
			north.paths = map[string]string{
				"/v1/apps/acme/network":  `{"environments":[{"name":"ci"},{"name":"stage"}]}`,
				"/v1/apps/boats/network": `{"environments":[{"name":"prod","ingress":{"requestsPerSecond":3.2,"serverErrors":0.005,"p95Seconds":0.21}}]}`,
			}
			south.paths = map[string]string{"/v1/apps/acme/network": `{"environments":[{"name":"prod"}]}`}

			Expect(run("net", "-A", "--since", "6h")).To(Succeed())

			Expect(north.asked[1].URL.Query().Get("since")).To(Equal("6h0m0s"))
			Expect(lines(out)).To(HaveExactElements(
				MatchRegexp(`^APP\s+ENV\s+REQ/S\s+5XX\s+P95\s+HOSTS\s+CONNS\s+NO ANSWER\s+DROPPED$`),
				MatchRegexp(`^acme\s+prod\s`),
				MatchRegexp(`^acme\s+stage\s`),
				MatchRegexp(`^acme\s+ci\s`),
				MatchRegexp(`^boats\s+prod\s+3.20\s+0.5%\s+210ms\s+0\s+0\s+0\s+0$`),
			))
		})

		It("narrows every app to one environment", func() {
			north.apps = `{"apps":[{"name":"acme","environments":[{"name":"ci","namespace":"ci-acme"},{"name":"prod","namespace":"prod-acme"}]}]}`
			north.paths = map[string]string{"/v1/apps/acme/network": `{"environments":[{"name":"ci"},{"name":"prod"}]}`}

			Expect(run("net", "-A", "-e", "prod")).To(Succeed())

			Expect(south.asked).To(HaveLen(1))
			Expect(lines(out)).To(HaveExactElements(HavePrefix("APP"), MatchRegexp(`^acme\s+prod\s`)))
		})
	})
})
