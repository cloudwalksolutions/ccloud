package cmd_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/cloudwalksolutions/ccloud/cmd"
	"github.com/cloudwalksolutions/ccloud/internal/cloud"
)

var _ = Describe("ccloud secrets push", func() {
	var (
		out, errs    *bytes.Buffer
		north, south *fakeGateway
		home         cloud.Cloud
		bin          string
	)

	run := func(args ...string) error {
		return cmd.Run(args, out, errs, home, "dev")
	}

	BeforeEach(func() {
		out, errs = &bytes.Buffer{}, &bytes.Buffer{}
		GinkgoT().Setenv("KUBECONFIG", filepath.Join(GinkgoT().TempDir(), "config"))
		north = &fakeGateway{hosts: []string{"ci", "stage", "feat-x"}}
		south = &fakeGateway{hosts: []string{"prod"}}
		home = servedBy(north, south)
		bin = signInTools()
	})

	It("needs the app's repo, which is where the env file is", func() {
		in(GinkgoT().TempDir())

		err := run("secrets", "push", "-e", "feat-x", "STRIPE_KEY")

		Expect(err).To(MatchError("run ccloud secrets push inside the app's repo"))
	})

	It("needs the environment named, since every one has secrets of its own", func() {
		in(acmeRepo())

		err := run("secrets", "push", "STRIPE_KEY")

		Expect(err).To(MatchError("which environment? ccloud secrets push --env <env>, such as prod, stage, ci or a feature environment's name"))
	})

	It("refuses to push without a terminal to confirm on, unless told to plan or to push unasked", func() {
		in(acmeRepo())

		err := run("secrets", "push", "-e", "feat-x", "STRIPE_KEY")

		Expect(err).To(MatchError("pushing adds versions to acme's secrets; pass --dry-run to see what would change, or --yes to push without confirming"))
	})

	It("names a key your env file has no value for, before asking the cloud anything", func() {
		repo := acmeRepo()
		in(repo)
		writeEnv(repo, "STRIPE_KEY=sk_test_123\nSECRET_KEY=\n")

		err := run("secrets", "push", "-e", "feat-x", "--dry-run", "STRIPE_KEY", "SECRET_KEY")

		Expect(err).To(MatchError("SECRET_KEY has no value in src/api/.env"))
		Expect(north.asked).To(BeEmpty())
	})

	Context("with the environment running", func() {
		var (
			repo    string
			secrets *fakeSecretManager
			cluster *fakeCluster
		)

		BeforeEach(func() {
			north.hosts = []string{"ci", "stage", "feat-x", "prod"}
			south.hosts = nil
			repo = acmeRepo()
			in(repo)
			writeEnv(repo, "STRIPE_KEY=sk_test_123\nSECRET_KEY=\"has space #hash\"\nSTRIPE_FOO=1\n")
			secrets = &fakeSecretManager{values: map[string]string{
				"acme-dev/nonprod-stripe-key": "sk_test_000",
				"acme-dev/nonprod-secret-key": "has space #hash",
			}}
			server := httptest.NewServer(http.HandlerFunc(secrets.serve))
			DeferCleanup(server.Close)
			home.Env.SecretManager = server.URL
			tool(bin, "gcloud", `[ "$*" = "auth application-default print-access-token" ] && echo adc-token`)

			cluster = newFakeCluster()
			cluster.signIn("north1")
			cluster.secretsOf("feat-x-acme", "acme-dev", "nonprod-")
			cluster.secretsOf("stage-acme", "acme-stage", "nonprod-")
			cluster.secretsOf("prod-acme", "acme-prod", "prod-")
		})

		It("names a key the environment's API does not get from a secret, and creates nothing", func() {
			err := run("secrets", "push", "-e", "feat-x", "--dry-run", "STRIPE_KEY", "STRIPE_FOO")

			Expect(err).To(MatchError("acme's feat-x gives its server no STRIPE_FOO from a secret; declare it in the app's chart and deploy before pushing"))
			Expect(secrets.requests).To(BeEmpty())
		})

		It("pushes the first value of a key the chart declares before the API reads it, matching it by name", func() {
			cluster.object("/apis/external-secrets.io/v1/namespaces/feat-x-acme/externalsecrets", map[string]any{
				"apiVersion": "external-secrets.io/v1", "kind": "ExternalSecretList", "items": []any{map[string]any{
					"metadata": map[string]any{"name": "app-secrets"},
					"spec": map[string]any{
						"secretStoreRef": map[string]any{"kind": "SecretStore", "name": "secret-store"},
						"data": []any{
							map[string]any{"secretKey": "stripe-foo", "remoteRef": map[string]any{"key": "nonprod-stripe-foo"}},
						},
					},
				}},
			})
			secrets.empty = map[string]bool{"acme-dev/nonprod-stripe-foo": true}

			Expect(run("secrets", "push", "-e", "feat-x", "--dry-run", "STRIPE_FOO")).To(Succeed())

			Expect(out.String()).To(Equal("src/api/.env → acme's feat-x secrets in acme-dev:\n" +
				"  STRIPE_FOO  nonprod-stripe-foo  first version  1…\n" +
				"Nothing was pushed: --dry-run.\n"))
		})

		It("refuses a secret the platform publishes itself, which would only be overwritten", func() {
			home.Env.Published = []string{"^nonprod-secret-"}

			err := run("secrets", "push", "-e", "feat-x", "--dry-run", "STRIPE_KEY", "SECRET_KEY")

			Expect(err).To(MatchError("the platform publishes nonprod-secret-key itself; ccloud secrets push cannot set it"))
			Expect(secrets.requests).To(BeEmpty())
		})

		DescribeTable("refuses a key whose kind does not match the environment, unless forced",
			func(value, env, kind string) {
				writeEnv(repo, "STRIPE_KEY="+value+"\n")

				err := run("secrets", "push", "-e", env, "--dry-run", "STRIPE_KEY")

				Expect(err).To(MatchError("STRIPE_KEY looks like a " + kind + " key, which " + env + " must not get; pass --force if you mean it"))
				Expect(secrets.requests).To(BeEmpty())
			},
			Entry("a live key into a feature environment", "sk_live_999", "feat-x", "live"),
			Entry("a live publishable key into stage", "pk_live_999", "stage", "live"),
			Entry("a test key into prod", "sk_test_123", "prod", "test"),
		)

		It("names a secret the project does not hold, and never creates it", func() {
			delete(secrets.values, "acme-dev/nonprod-stripe-key")

			err := run("secrets", "push", "-e", "feat-x", "--yes", "STRIPE_KEY", "SECRET_KEY")

			Expect(err).To(MatchError("no secret nonprod-stripe-key in acme-dev; the app's project must declare it before a version can be added"))
			Expect(secrets.added).To(BeEmpty())
		})

		It("shows what each secret would become, with only the start of each value, and pushes nothing on a dry run", func() {
			delete(secrets.values, "acme-dev/nonprod-secret-key")
			secrets.empty = map[string]bool{"acme-dev/nonprod-secret-key": true}

			Expect(run("secrets", "push", "-e", "feat-x", "--dry-run", "STRIPE_KEY", "SECRET_KEY")).To(Succeed())

			Expect(out.String()).To(Equal("src/api/.env → acme's feat-x secrets in acme-dev:\n" +
				"  STRIPE_KEY  nonprod-stripe-key  changed        sk_t… → sk_t…\n" +
				"  SECRET_KEY  nonprod-secret-key  first version  has …\n" +
				"Nothing was pushed: --dry-run.\n"))
			Expect(errs.String()).To(Equal("Finding where acme runs in north1 and south1…\nAsking north1 which secrets acme's feat-x gets…\nReading 2 of acme's secrets from Google Secret Manager…\n"))
			Expect(secrets.added).To(BeEmpty())
		})

		It("adds no version when every value is already the latest, so re-running piles nothing up", func() {
			writeEnv(repo, "STRIPE_KEY=sk_test_000\nSECRET_KEY=\"has space #hash\"\n")

			Expect(run("secrets", "push", "-e", "feat-x", "--yes", "STRIPE_KEY", "SECRET_KEY")).To(Succeed())

			Expect(out.String()).To(Equal("src/api/.env already matches acme's feat-x secrets in acme-dev.\n"))
			Expect(secrets.added).To(BeEmpty())
		})

		It("adds a version of each secret that would change, then says when the environment reads it", func() {
			cluster.refreshes("feat-x-acme", "1h")

			Expect(run("secrets", "push", "-e", "feat-x", "--yes", "STRIPE_KEY", "SECRET_KEY")).To(Succeed())

			Expect(out.String()).To(Equal("src/api/.env → acme's feat-x secrets in acme-dev:\n" +
				"  STRIPE_KEY  nonprod-stripe-key  changed    sk_t… → sk_t…\n" +
				"  SECRET_KEY  nonprod-secret-key  unchanged\n" +
				"Pushed 1 secret to acme-dev; feat-x reads it within 1h.\n"))
			Expect(errs.String()).To(HaveSuffix("Reading 2 of acme's secrets from Google Secret Manager…\nAdding 1 version in acme-dev…\n"))
			Expect(secrets.added).To(Equal([]string{"acme-dev/nonprod-stripe-key"}))
			Expect(secrets.values["acme-dev/nonprod-stripe-key"]).To(Equal("sk_test_123"))
		})

		It("pushes nothing when what you type is not the environment's name", func() {
			atTerminal("prod\n")

			err := run("secrets", "push", "-e", "feat-x", "STRIPE_KEY")

			Expect(out.String()).To(HaveSuffix("  STRIPE_KEY  nonprod-stripe-key  changed  sk_t… → sk_t…\nThis adds 1 version in acme-dev.\nType feat-x to push it: "))
			Expect(err).To(MatchError(`you typed "prod", not "feat-x"; nothing was pushed`))
			Expect(secrets.added).To(BeEmpty())
		})

		It("cautions you about prod before anything is read, then pushes a live key once you type prod, never showing the value", func() {
			atTerminal("prod\n")
			writeEnv(repo, "STRIPE_KEY=sk_live_999\n")
			secrets.values["acme-prod/prod-stripe-key"] = "sk_live_000"

			Expect(run("secrets", "push", "-e", "prod", "STRIPE_KEY")).To(Succeed())

			Expect(errs.String()).To(HavePrefix("CAUTION: these are acme's production secrets, and a wrong value breaks the live app at its next refresh.\n"))
			Expect(out.String()).To(HaveSuffix("Type prod to push it: Pushed 1 secret to acme-prod; prod reads it at its next refresh.\n"))
			Expect(out.String() + errs.String()).NotTo(ContainSubstring("sk_live_999"))
			Expect(secrets.values["acme-prod/prod-stripe-key"]).To(Equal("sk_live_999"))
		})

		It("says so when you may not read the secrets, as developers may not in prod, and pushes nothing", func() {
			writeEnv(repo, "STRIPE_KEY=sk_live_999\n")
			secrets.refused = map[string]bool{"acme-prod/prod-stripe-key": true}

			err := run("secrets", "push", "-e", "prod", "--yes", "STRIPE_KEY")

			Expect(err).To(MatchError("you may not read acme's prod-stripe-key in acme-prod, so nothing was pushed"))
			Expect(secrets.added).To(BeEmpty())
		})

		It("says so when you may read but not push, naming each secret refused", func() {
			secrets.readOnly = map[string]bool{"acme-dev/nonprod-stripe-key": true}

			err := run("secrets", "push", "-e", "feat-x", "--yes", "STRIPE_KEY")

			Expect(err).To(MatchError("you may not push acme's nonprod-stripe-key in acme-dev"))
			Expect(secrets.added).To(BeEmpty())
		})

		It("pushes nothing when you do not finish signing in to Google", func() {
			tool(bin, "gcloud", `[ "$*" = "auth application-default login" ] && { echo "Aborted by user." >&2; exit 1; }; exit 1`)

			err := run("secrets", "push", "-e", "feat-x", "--yes", "STRIPE_KEY")

			Expect(err).To(MatchError("signing in to Google failed, so nothing was pushed"))
			Expect(secrets.requests).To(BeEmpty())
		})

		It("stops rather than signing you in again when Google refuses your sign-in", func() {
			tool(bin, "gcloud", `echo stale-token`)

			err := run("secrets", "push", "-e", "feat-x", "--yes", "STRIPE_KEY")

			Expect(err).To(MatchError("your Google sign-in was refused for acme's secrets, so nothing was pushed"))
		})

		It("lists the environments that exist when you name one that does not", func() {
			err := run("secrets", "push", "-e", "feat-z", "--yes", "STRIPE_KEY")

			Expect(err).To(MatchError("no region hosts acme's feat-z; it has ci (north1), stage (north1), feat-x (north1), prod (north1)"))
		})

		It("sends you to sign in to the region running the environment", func() {
			err := run("secrets", "push", "-e", "feat-x", "-r", "south1", "--yes", "STRIPE_KEY")

			Expect(err).To(MatchError("you have not signed in to south1 yet; run ccloud clusters auth --region south1"))
		})

		It("says so when the environment runs no API whose secrets to push", func() {
			err := run("secrets", "push", "-e", "ci", "--yes", "STRIPE_KEY")

			Expect(err).To(MatchError("acme's ci in north1 runs no web whose secrets to push"))
		})

		It("says so when Secret Manager cannot be reached", func() {
			home.Env.SecretManager = "http://127.0.0.1:1"

			err := run("secrets", "push", "-e", "feat-x", "--yes", "STRIPE_KEY")

			Expect(err).To(MatchError(ContainSubstring("reading nonprod-stripe-key from acme-dev: ")))
		})

		It("names a secret Secret Manager would not take a version of", func() {
			secrets.failing = map[string]bool{"acme-dev/nonprod-stripe-key": true}

			err := run("secrets", "push", "-e", "feat-x", "--yes", "STRIPE_KEY")

			Expect(err).To(MatchError("adding a version of nonprod-stripe-key in acme-dev: secret manager answered 500"))
		})

		It("pushes a key of the wrong kind when you force it", func() {
			writeEnv(repo, "STRIPE_KEY=sk_live_999\n")

			Expect(run("secrets", "push", "-e", "feat-x", "--yes", "--force", "STRIPE_KEY")).To(Succeed())

			Expect(secrets.values["acme-dev/nonprod-stripe-key"]).To(Equal("sk_live_999"))
		})

		It("colors a change yellow and a first version green, when asked to, as on a terminal", func() {
			GinkgoT().Setenv("CLICOLOR_FORCE", "1")
			delete(secrets.values, "acme-dev/nonprod-secret-key")
			secrets.empty = map[string]bool{"acme-dev/nonprod-secret-key": true}

			Expect(run("secrets", "push", "-e", "feat-x", "--dry-run", "STRIPE_KEY", "SECRET_KEY")).To(Succeed())

			Expect(out.String()).To(ContainSubstring("  \x1b[33mchanged\x1b[0m        sk_t… → sk_t…\n"))
			Expect(out.String()).To(ContainSubstring("  \x1b[32mfirst version\x1b[0m  has …\n"))
		})

		It("adds every version at once", func() {
			writeEnv(repo, "STRIPE_KEY=sk_test_123\nSECRET_KEY=new\n")
			var adding sync.WaitGroup
			var together atomic.Int32
			adding.Add(2)
			secrets.asking = func(r *http.Request) {
				if r.Method != http.MethodPost {
					return
				}
				adding.Done()
				both := make(chan struct{})
				go func() { adding.Wait(); close(both) }()
				select {
				case <-both:
					together.Add(1)
				case <-time.After(time.Second):
				}
			}

			Expect(run("secrets", "push", "-e", "feat-x", "--yes", "STRIPE_KEY", "SECRET_KEY")).To(Succeed())

			Expect(together.Load()).To(BeEquivalentTo(2))
		})
	})
})

func (f *fakeCluster) refreshes(namespace, interval string) {
	list := f.objects["/apis/external-secrets.io/v1/namespaces/"+namespace+"/externalsecrets"].(map[string]any)
	list["items"].([]any)[0].(map[string]any)["spec"].(map[string]any)["refreshInterval"] = interval
}
