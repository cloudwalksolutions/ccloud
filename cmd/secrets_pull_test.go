package cmd_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/cloudwalksolutions/ccloud/cmd"
	"github.com/cloudwalksolutions/ccloud/internal/cloud"
)

var _ = Describe("ccloud secrets pull", func() {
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
		north = &fakeGateway{hosts: []string{"ci", "stage"}}
		south = &fakeGateway{hosts: []string{"prod"}}
		home = servedBy(north, south)
		bin = signInTools()
	})

	It("needs the app's repo, which is where the env file goes", func() {
		in(GinkgoT().TempDir())

		err := run("secrets", "pull", "-e", "feat-x", "-r", "north1")

		Expect(err).To(MatchError("run ccloud secrets pull inside the app's repo"))
	})

	Context("on a machine kept to dev secrets by your own config", func() {
		BeforeEach(func() {
			yours := GinkgoT().TempDir()
			GinkgoT().Setenv("HOME", yours)
			Expect(os.MkdirAll(filepath.Join(yours, ".config", "ccloud"), 0o755)).To(Succeed())
			Expect(os.WriteFile(filepath.Join(yours, ".config", "ccloud", "config.yaml"), []byte("devSecretsOnly: true\n"), 0o600)).To(Succeed())
		})

		It("pulls neither stage nor prod, and says which setting stopped it", func() {
			in(acmeRepo())

			err := run("secrets", "pull", "-e", "stage", "-r", "north1", "--file", "stage.env")

			Expect(err).To(MatchError("pulling stage's secrets is turned off by devSecretsOnly in ~/.config/ccloud/config.yaml"))
		})

		It("goes on to the region when your shell lifts it for one command", func() {
			GinkgoT().Setenv("CCLOUD_DEV_SECRETS_ONLY", "false")
			in(acmeRepo())

			err := run("secrets", "pull", "-e", "stage", "-r", "north1", "--file", "stage.env")

			Expect(err).To(MatchError("you have not signed in to north1 yet; run ccloud clusters auth --region north1"))
		})

		It("goes on to the region when the app's own config allows what yours turns off", func() {
			repo := acmeRepo()
			Expect(os.WriteFile(filepath.Join(repo, ".ccloud", "app.yaml"), []byte("app: acme\ndevSecretsOnly: false\n"), 0o600)).To(Succeed())
			in(repo)

			err := run("secrets", "pull", "-e", "stage", "-r", "north1", "--file", "stage.env")

			Expect(err).To(MatchError("you have not signed in to north1 yet; run ccloud clusters auth --region north1"))
		})
	})

	It("obeys the setting in your shell over the app's config", func() {
		GinkgoT().Setenv("CCLOUD_DEV_SECRETS_ONLY", "true")
		repo := acmeRepo()
		Expect(os.WriteFile(filepath.Join(repo, ".ccloud", "app.yaml"), []byte("app: acme\ndevSecretsOnly: false\n"), 0o600)).To(Succeed())
		in(repo)

		err := run("secrets", "pull", "-e", "prod", "-r", "north1", "--file", "prod.env")

		Expect(err).To(MatchError("pulling prod's secrets is turned off by CCLOUD_DEV_SECRETS_ONLY"))
	})

	It("says so when no feature environment is running to copy", func() {
		in(acmeRepo())

		err := run("secrets", "pull")

		Expect(err).To(MatchError("no feature environment of acme is running to copy; open a pull request, or name one with -e"))
	})

	It("asks which feature environment to copy when several are running", func() {
		north.hosts = []string{"ci", "feat-a", "feat-b"}
		in(acmeRepo())

		err := run("secrets", "pull")

		Expect(err).To(MatchError("acme has 2 feature environments running, feat-a and feat-b; name the one to copy with -e"))
	})

	Context("with a feature environment running", func() {
		var (
			repo    string
			secrets *fakeSecretManager
			cluster *fakeCluster
		)

		writeEnvFile := func(contents string) { writeEnv(repo, contents) }

		envFile := func() string {
			written, err := os.ReadFile(filepath.Join(repo, "src", "api", ".env"))
			Expect(err).NotTo(HaveOccurred())
			return string(written)
		}

		BeforeEach(func() {
			north.hosts = []string{"ci", "stage", "feat-x"}
			repo = acmeRepo()
			in(repo)
			secrets = &fakeSecretManager{values: map[string]string{
				"acme-dev/nonprod-stripe-key": "sk_test_123",
				"acme-dev/nonprod-secret-key": "has space #hash",
			}}
			server := httptest.NewServer(http.HandlerFunc(secrets.serve))
			DeferCleanup(server.Close)
			home.Env.SecretManager = server.URL
			tool(bin, "gcloud", `[ "$*" = "auth application-default print-access-token" ] && echo adc-token`)

			cluster = newFakeCluster()
			cluster.signIn("north1")
			cluster.secretsOf("feat-x-acme", "acme-dev", "nonprod-")
		})

		It("copies the dev project's secrets when you ask for dev, with no feature environment running, even on a machine kept to dev secrets", func() {
			GinkgoT().Setenv("CCLOUD_DEV_SECRETS_ONLY", "true")
			north.hosts = []string{"ci", "stage"}
			cluster.secretsOf("stage-acme", "acme-stage", "nonprod-")
			secrets.values["acme-stage/nonprod-stripe-key"] = "stage's own"
			cluster.object("/apis/external-secrets.io/v1/namespaces/ci-acme/secretstores/gcp", map[string]any{
				"apiVersion": "external-secrets.io/v1", "kind": "SecretStore", "metadata": map[string]any{"name": "gcp"},
				"spec": map[string]any{"provider": map[string]any{"gcpsm": map[string]any{"projectID": "acme-dev"}}},
			})

			Expect(run("secrets", "pull", "-e", "dev")).To(Succeed())

			Expect(envFile()).To(Equal("STRIPE_KEY=sk_test_123\nSECRET_KEY=\"has space #hash\"\n"))
			Expect(out.String()).To(HavePrefix("src/api/.env, from acme's dev secrets in acme-dev:\n"))
			Expect(secrets.requests).NotTo(ContainElement(ContainSubstring("acme-stage")))
		})

		It("copies prod into the file you name, cautioning that the file holds live credentials", func() {
			secrets.values["acme-prod/prod-stripe-key"] = "sk_live_123"
			secrets.values["acme-prod/prod-secret-key"] = "live"
			cluster.secretsOf("prod-acme", "acme-prod", "prod-")

			Expect(run("secrets", "pull", "-e", "prod", "-r", "north1", "--file", "prod.env")).To(Succeed())

			written, err := os.ReadFile(filepath.Join(repo, "prod.env"))
			Expect(err).NotTo(HaveOccurred())
			Expect(string(written)).To(Equal("STRIPE_KEY=sk_live_123\nSECRET_KEY=live\n"))
			Expect(errs.String()).To(HaveSuffix("CAUTION: these are acme's production secrets, and prod.env now holds live credentials.\n"))
		})

		It("writes stage's secrets only into a file you name, never the env file your local API runs on", func() {
			cluster.secretsOf("stage-acme", "acme-dev", "nonprod-")

			err := run("secrets", "pull", "-e", "stage", "-r", "north1")

			Expect(err).To(MatchError("stage's secrets go only into a file you name; pass --file"))
			Expect(filepath.Join(repo, "src", "api", ".env")).NotTo(BeAnExistingFile())
		})

		It("names prod's secrets you may not read without sending you to the app's developers, who cannot read them either", func() {
			secrets.refused = map[string]bool{"acme-prod/prod-stripe-key": true}
			secrets.values["acme-prod/prod-secret-key"] = "live"
			cluster.secretsOf("prod-acme", "acme-prod", "prod-")

			err := run("secrets", "pull", "-e", "prod", "-r", "north1", "--file", "prod.env")

			Expect(err).To(MatchError("you may not read acme's prod-stripe-key in acme-prod"))
		})

		It("signs you in to Google on stderr when it has no credentials for you, then pulls", func() {
			tool(bin, "gcloud", `case "$*" in
  "auth application-default login") : > "$0.signed-in"; echo "Credentials saved." ;;
  *) [ -f "$0.signed-in" ] && echo adc-token || { echo "Your default credentials were not found." >&2; exit 1; } ;;
esac`)

			Expect(run("secrets", "pull")).To(Succeed())

			Expect(errs.String()).To(HaveSuffix("gets…\nSigning you in to Google to read acme's secrets…\nCredentials saved.\nReading 2 of acme's secrets from Google Secret Manager…\n"))
			Expect(out.String()).To(HavePrefix("src/api/.env, from acme's feat-x in north1:\n"))
			Expect(envFile()).To(HavePrefix("STRIPE_KEY=sk_test_123\n"))
		})

		It("stops rather than signing you in again when Google still refuses you after signing in", func() {
			tool(bin, "gcloud", `case "$*" in
  "auth application-default login") : > "$0.signed-in" ;;
  *) [ -f "$0.signed-in" ] && echo stale-token || exit 1 ;;
esac`)

			err := run("secrets", "pull")

			Expect(err).To(MatchError("your Google sign-in was refused for acme's secrets, so nothing was pulled"))
		})

		It("writes nothing when you do not finish signing in to Google", func() {
			tool(bin, "gcloud", `[ "$*" = "auth application-default login" ] && { echo "Aborted by user." >&2; exit 1; }; exit 1`)

			err := run("secrets", "pull")

			Expect(err).To(MatchError("signing in to Google failed, so nothing was pulled"))
			Expect(filepath.Join(repo, "src", "api", ".env")).NotTo(BeAnExistingFile())
		})

		It("names the secrets you may not read, and writes none, when you are not one of the app's developers", func() {
			secrets.refused = map[string]bool{"acme-dev/nonprod-stripe-key": true}

			err := run("secrets", "pull")

			Expect(err).To(MatchError("you may not read acme's nonprod-stripe-key in acme-dev; ask to be added to acme's developers"))
			Expect(filepath.Join(repo, "src", "api", ".env")).NotTo(BeAnExistingFile())
		})

		It("reads every secret at once", func() {
			var asked sync.WaitGroup
			var together atomic.Int32
			asked.Add(2)
			secrets.asking = func(*http.Request) {
				asked.Done()
				both := make(chan struct{})
				go func() { asked.Wait(); close(both) }()
				select {
				case <-both:
					together.Add(1)
				case <-time.After(time.Second):
				}
			}

			Expect(run("secrets", "pull")).To(Succeed())

			Expect(together.Load()).To(BeEquivalentTo(2))
		})

		It("names a secret the environment expects that its project lacks", func() {
			delete(secrets.values, "acme-dev/nonprod-secret-key")

			err := run("secrets", "pull")

			Expect(err).To(MatchError("reading nonprod-secret-key from acme-dev: secret manager answered 404"))
		})

		It("says so when Secret Manager cannot be reached", func() {
			home.Env.SecretManager = "http://127.0.0.1:1"

			err := run("secrets", "pull")

			Expect(err).To(MatchError(ContainSubstring("reading nonprod-stripe-key from acme-dev: ")))
		})

		It("copies the feature environment you name, wherever it runs", func() {
			north.hosts = []string{"feat-x", "feat-y"}

			Expect(run("secrets", "pull", "-e", "feat-x")).To(Succeed())

			Expect(out.String()).To(HavePrefix("src/api/.env, from acme's feat-x in north1:\n"))
		})

		It("sends you to sign in to the region running the environment", func() {
			err := run("secrets", "pull", "-e", "feat-x", "-r", "south1")

			Expect(err).To(MatchError("you have not signed in to south1 yet; run ccloud clusters auth --region south1"))
		})

		It("says so when the environment runs no API to copy", func() {
			err := run("secrets", "pull", "-e", "feat-z", "-r", "north1")

			Expect(err).To(MatchError("acme's feat-z in north1 runs no web to copy"))
		})

		It("names the secret store it could not find, rather than blaming the API", func() {
			delete(cluster.objects, "/apis/external-secrets.io/v1/namespaces/feat-x-acme/secretstores/secret-store")

			err := run("secrets", "pull")

			Expect(err).To(MatchError(HavePrefix("reading secret store secret-store: ")))
		})

		It("says so when it cannot ask where the app's environments run", func() {
			south.refuse = http.StatusBadGateway

			err := run("secrets", "pull")

			Expect(err).To(MatchError(HavePrefix("asking south1 where acme runs")))
		})

		It("writes the secrets the environment's API gets, under the names it gets them, into a new env file", func() {
			Expect(run("secrets", "pull")).To(Succeed())

			Expect(envFile()).To(Equal("STRIPE_KEY=sk_test_123\nSECRET_KEY=\"has space #hash\"\n"))
			Expect(out.String()).To(Equal("src/api/.env, from acme's feat-x in north1:\n  added    STRIPE_KEY\n  added    SECRET_KEY\n"))
			Expect(errs.String()).To(Equal("Finding where acme runs in north1 and south1…\nAsking north1 which secrets acme's feat-x gets…\nReading 2 of acme's secrets from Google Secret Manager…\n"))
		})

		It("writes to the env file you name, from the repo's root, when your API reads another", func() {
			Expect(os.MkdirAll(filepath.Join(repo, "src", "web"), 0o755)).To(Succeed())
			in(filepath.Join(repo, "src", "web"))

			Expect(run("secrets", "pull", "--file", "server/.env.local")).To(Succeed())

			written, err := os.ReadFile(filepath.Join(repo, "server", ".env.local"))
			Expect(err).NotTo(HaveOccurred())
			Expect(string(written)).To(HavePrefix("STRIPE_KEY=sk_test_123\n"))
			Expect(out.String()).To(HavePrefix("server/.env.local, from acme's feat-x in north1:\n"))
		})

		It("adds only what your env file lacks, leaving your own settings and notes as they are", func() {
			writeEnvFile("# local\nDB_HOST=localhost\nSECRET_KEY=\"has space #hash\"\n")

			Expect(run("secrets", "pull")).To(Succeed())

			Expect(envFile()).To(Equal("# local\nDB_HOST=localhost\nSECRET_KEY=\"has space #hash\"\nSTRIPE_KEY=sk_test_123\n"))
			Expect(out.String()).To(Equal("src/api/.env, from acme's feat-x in north1:\n  added    STRIPE_KEY\n1 unchanged.\n"))
		})

		It("colors what it added green and what it changed yellow, when asked to, as on a terminal", func() {
			GinkgoT().Setenv("CLICOLOR_FORCE", "1")
			writeEnvFile("STRIPE_KEY=sk_live_999\n")

			Expect(run("secrets", "pull", "--force")).To(Succeed())

			Expect(out.String()).To(ContainSubstring("  \x1b[32madded  \x1b[0m  SECRET_KEY\n"))
			Expect(out.String()).To(ContainSubstring("  \x1b[33mchanged\x1b[0m  STRIPE_KEY\n"))
		})

		It("says your env file already matches when it has every value", func() {
			writeEnvFile("STRIPE_KEY=sk_test_123\nSECRET_KEY=\"has space #hash\"\n")

			Expect(run("secrets", "pull")).To(Succeed())

			Expect(out.String()).To(Equal("src/api/.env already matches acme's feat-x in north1.\n"))
		})

		It("starts its additions on their own line when your file's last line has no newline", func() {
			writeEnvFile("DB_HOST=localhost")

			Expect(run("secrets", "pull")).To(Succeed())

			Expect(envFile()).To(HavePrefix("DB_HOST=localhost\nSTRIPE_KEY=sk_test_123\n"))
		})

		It("changes nothing when a value differs, showing the start of each so you can tell which to keep", func() {
			writeEnvFile("STRIPE_KEY=sk_live_999\n")

			err := run("secrets", "pull")

			Expect(err).To(MatchError("src/api/.env differs from acme's feat-x; pass --force to replace:\n  STRIPE_KEY  sk_l… → sk_t…"))
			Expect(envFile()).To(Equal("STRIPE_KEY=sk_live_999\n"))
		})

		It("replaces values that differ where they stand, when you force it", func() {
			writeEnvFile("# mine\nSTRIPE_KEY=sk_live_999\nOTHER=1\n")

			Expect(run("secrets", "pull", "--force")).To(Succeed())

			Expect(envFile()).To(Equal("# mine\nSTRIPE_KEY=sk_test_123\nOTHER=1\nSECRET_KEY=\"has space #hash\"\n"))
			Expect(out.String()).To(Equal("src/api/.env, from acme's feat-x in north1:\n  added    SECRET_KEY\n  changed  STRIPE_KEY\n"))
		})
	})
})

func (f *fakeCluster) secretsOf(namespace, project, prefix string) {
	f.object("/apis/apps/v1/namespaces/"+namespace+"/deployments/web", map[string]any{
		"apiVersion": "apps/v1", "kind": "Deployment", "metadata": map[string]any{"name": "web"},
		"spec": map[string]any{"template": map[string]any{"spec": map[string]any{"containers": []any{
			map[string]any{"name": "sidecar", "env": []any{secretEnv("SIDECAR_KEY", "app-secrets", "stripe-key")}},
			map[string]any{"name": "server", "env": []any{
				map[string]any{"name": "LIFECYCLE", "value": "feat-x"},
				secretEnv("STRIPE_KEY", "app-secrets", "stripe-key"),
				secretEnv("DB_PASSWORD", "crunchydb-pguser-crunchydb", "password"),
				secretEnv("SECRET_KEY", "app-secrets", "secret-key"),
			}},
		}}}},
	})
	f.object("/apis/external-secrets.io/v1/namespaces/"+namespace+"/externalsecrets", map[string]any{
		"apiVersion": "external-secrets.io/v1", "kind": "ExternalSecretList", "items": []any{map[string]any{
			"metadata": map[string]any{"name": "app-secrets"},
			"spec": map[string]any{
				"secretStoreRef": map[string]any{"kind": "SecretStore", "name": "secret-store"},
				"target":         map[string]any{"name": "app-secrets"},
				"data": []any{
					map[string]any{"secretKey": "stripe-key", "remoteRef": map[string]any{"key": prefix + "stripe-key"}},
					map[string]any{"secretKey": "secret-key", "remoteRef": map[string]any{"key": prefix + "secret-key"}},
				},
			},
		}},
	})
	f.object("/apis/external-secrets.io/v1/namespaces/"+namespace+"/secretstores/secret-store", map[string]any{
		"apiVersion": "external-secrets.io/v1", "kind": "SecretStore", "metadata": map[string]any{"name": "secret-store"},
		"spec": map[string]any{"provider": map[string]any{"gcpsm": map[string]any{"projectID": project}}},
	})
}

func secretEnv(name, secret, key string) map[string]any {
	return map[string]any{"name": name, "valueFrom": map[string]any{"secretKeyRef": map[string]any{"name": secret, "key": key}}}
}

type fakeSecretManager struct {
	mu       sync.Mutex
	values   map[string]string
	empty    map[string]bool
	refused  map[string]bool
	readOnly map[string]bool
	failing  map[string]bool
	asking   func(*http.Request)
	requests []string
	added    []string
}

func (m *fakeSecretManager) serve(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	m.requests = append(m.requests, r.Method+" "+r.URL.Path)
	m.mu.Unlock()
	if m.asking != nil {
		m.asking(r)
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/projects/"), "/")
	name, adding := strings.CutSuffix(parts[0]+"/"+parts[2], ":addVersion")
	m.mu.Lock()
	value, ok := m.values[name]
	m.mu.Unlock()
	switch {
	case r.Header.Get("Authorization") != "Bearer adc-token":
		http.Error(w, `{"error":{"code":401,"status":"UNAUTHENTICATED"}}`, http.StatusUnauthorized)
	case m.refused[name] || adding && m.readOnly[name]:
		http.Error(w, `{"error":{"code":403,"status":"PERMISSION_DENIED"}}`, http.StatusForbidden)
	case adding && m.failing[name]:
		http.Error(w, `{"error":{"code":500,"status":"INTERNAL"}}`, http.StatusInternalServerError)
	case !ok && !m.empty[name]:
		http.Error(w, `{"error":{"code":404,"status":"NOT_FOUND"}}`, http.StatusNotFound)
	case adding:
		m.add(name, r)
		_ = json.NewEncoder(w).Encode(map[string]any{"name": r.URL.Path + "/versions/2"})
	case len(parts) == 3:
		_ = json.NewEncoder(w).Encode(map[string]any{"name": r.URL.Path})
	case !ok:
		http.Error(w, `{"error":{"code":404,"status":"NOT_FOUND"}}`, http.StatusNotFound)
	default:
		_ = json.NewEncoder(w).Encode(map[string]any{"payload": map[string]any{"data": base64.StdEncoding.EncodeToString([]byte(value))}})
	}
}

func (m *fakeSecretManager) add(name string, r *http.Request) {
	var version struct {
		Payload struct {
			Data []byte `json:"data"`
		} `json:"payload"`
	}
	Expect(json.NewDecoder(r.Body).Decode(&version)).To(Succeed())
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[name] = string(version.Payload.Data)
	m.added = append(m.added, name)
}

func in(dir string) {
	GinkgoHelper()
	was, err := os.Getwd()
	Expect(err).NotTo(HaveOccurred())
	Expect(os.Chdir(dir)).To(Succeed())
	DeferCleanup(os.Chdir, was)
}

func writeEnv(repo, contents string) {
	GinkgoHelper()
	Expect(os.MkdirAll(filepath.Join(repo, "src", "api"), 0o755)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(repo, "src", "api", ".env"), []byte(contents), 0o600)).To(Succeed())
}

func acmeRepo() string {
	root := GinkgoT().TempDir()
	Expect(os.MkdirAll(filepath.Join(root, ".ccloud"), 0o755)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(root, ".ccloud", "app.yaml"), []byte("app: acme\n"), 0o600)).To(Succeed())
	return root
}
