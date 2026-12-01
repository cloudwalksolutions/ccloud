package cmd_test

import (
	"bytes"
	"net/http"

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

			Expect(err).To(MatchError(ContainSubstring("[all-apps app]")))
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
			north.summaries = map[string]string{"acme": `{"pulls":[],"flow":{},"delivery":{},"ci":[]}`, "boats": `not a summary`}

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
			north.summaries = map[string]string{"acme": `{"pulls":[
				{"number":105,"checks":[{"flow":"api-tests","status":"Succeeded"},{"flow":"web-tests","status":"Failed"}]},
				{"number":106,"checks":[{"flow":"api-tests","status":"Running"}]}],
				"flow":{"merged":2,"openToMergeHours":12},"delivery":{"deploys":1,"mergeToProdHours":1.5},
				"ci":[{"flow":"api-tests","runs":3,"firstTryPassRate":0.6666666667},{"flow":"web-tests","runs":1,"firstTryPassRate":1}]}`}
			south.summaries = map[string]string{"boats": `{"pulls":[],"flow":{},"delivery":{},"ci":[]}`}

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
})
