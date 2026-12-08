package cmd_test

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/cloudwalksolutions/ccloud/cmd"
)

var _ = Describe("ccloud clusters credentials", func() {
	var (
		bin     string
		calls   string
		out     *bytes.Buffer
		address string
	)

	freeAddress := func() string {
		probe, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = probe.Close() }()
		return probe.Addr().String()
	}

	BeforeEach(func() {
		bin = GinkgoT().TempDir()
		calls = filepath.Join(GinkgoT().TempDir(), "calls")
		GinkgoT().Setenv("PATH", bin)
		out = &bytes.Buffer{}
		address = freeAddress()
		GinkgoT().Setenv("KUBERNETES_EXEC_INFO", `{"apiVersion":"client.authentication.k8s.io/v1","kind":"ExecCredential","spec":{"interactive":true,"cluster":{"server":"https://api.example.test","proxy-url":"socks5://`+address+`"}}}`)
	})

	It("stops waiting for your sign-in when kubectl gives up", func(ctx SpecContext) {
		tunnel, err := net.Listen("tcp", address)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(tunnel.Close)
		tool(bin, "kubectl-oidc_login", `exec /bin/sleep 5`)
		interrupted, interrupt := context.WithCancel(ctx)
		time.AfterFunc(100*time.Millisecond, interrupt)

		err = cmd.RunContext(interrupted, []string{"clusters", "credentials", "--region", "north1"}, out, out, example, "dev")

		Expect(err).To(HaveOccurred())
	}, SpecTimeout(3*time.Second))

	It("hands kubectl your token from the cloud's issuer over the tunnel already open, without opening another", func() {
		tunnel, err := net.Listen("tcp", address)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(tunnel.Close)
		tool(bin, "cloudflared", `echo "cloudflared $*" >> `+calls)
		tool(bin, "kubectl-oidc_login", `echo "oidc-login $*" >> `+calls+`; echo '{"kind":"ExecCredential","status":{"token":"id-token"}}'`)

		Expect(cmd.Run([]string{"clusters", "credentials", "--region", "north1"}, out, out, example, "dev")).To(Succeed())

		Expect(out.String()).To(ContainSubstring(`"token":"id-token"`))
		recorded, _ := os.ReadFile(calls)
		Expect(string(recorded)).NotTo(ContainSubstring("cloudflared"))
		Expect(string(recorded)).To(ContainSubstring("get-token --oidc-issuer-url=https://issuer.example.test --oidc-client-id=client.example.test --oidc-client-secret=public-desktop-secret --oidc-extra-scope=email"))
	})

	It("sends you to sign in when run by hand rather than by kubectl for a ccloud context", func() {
		GinkgoT().Setenv("KUBERNETES_EXEC_INFO", "")

		err := cmd.Run([]string{"clusters", "credentials", "--region", "north1"}, out, out, example, "dev")

		Expect(err).To(MatchError("kubectl runs this for a ccloud context; sign in with ccloud clusters auth"))
	})

	It("opens the region's tunnel when none is listening, hands kubectl your token once it is up, and notes the tunnel for auth logout to stop", func() {
		GinkgoT().Setenv("HOME", GinkgoT().TempDir())
		GinkgoT().Setenv("XDG_CACHE_HOME", GinkgoT().TempDir())
		cache, err := os.UserCacheDir()
		Expect(err).NotTo(HaveOccurred())
		tool(bin, "cloudflared", `echo "cloudflared $*" >> `+calls+`; exec /bin/sleep 0.5`)
		tool(bin, "kubectl-oidc_login", `echo '{"kind":"ExecCredential","status":{"token":"id-token"}}'`)
		go func() {
			defer GinkgoRecover()
			Eventually(calls).Should(BeAnExistingFile())
			tunnel, err := net.Listen("tcp", address)
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(tunnel.Close)
		}()

		Expect(cmd.Run([]string{"clusters", "credentials", "--region", "north1"}, out, out, example, "dev")).To(Succeed())

		Expect(out.String()).To(ContainSubstring(`"token":"id-token"`))
		Expect(os.ReadFile(filepath.Join(cache, "ccloud", "tunnels", "cluster-north1.pid"))).To(MatchRegexp(`^\d+$`))
	})

	It("gives up on a cloudflared that never opens the tunnel, when kubectl stops waiting", func(ctx SpecContext) {
		tool(bin, "cloudflared", `exec /bin/sleep 2`)
		impatient, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
		defer cancel()

		err := cmd.RunContext(impatient, []string{"clusters", "credentials", "--region", "north1"}, out, out, example, "dev")

		Expect(err).To(MatchError("cloudflared for k8s.north1.example.test did not open " + address + " in time"))
	}, SpecTimeout(5*time.Second))

	It("names cloudflared when it is not installed", func() {
		err := cmd.Run([]string{"clusters", "credentials", "--region", "north1"}, out, out, example, "dev")

		Expect(err).To(MatchError(HavePrefix("starting cloudflared for k8s.north1.example.test")))
	})

	It("opens the region's tunnel at the kubeconfig's proxy when none is listening, and says so when cloudflared cannot", func() {
		tool(bin, "cloudflared", `echo "cloudflared $*" >> `+calls+`; exit 1`)

		err := cmd.Run([]string{"clusters", "credentials", "--region", "north1"}, out, out, example, "dev")

		Expect(err).To(MatchError(ContainSubstring("cloudflared")))
		Expect(os.ReadFile(calls)).To(ContainSubstring("access tcp --hostname k8s.north1.example.test --url " + address))
	})
})
