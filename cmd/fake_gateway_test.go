package cmd_test

import (
	"cmp"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/cloudwalksolutions/ccloud/internal/cloud"
)

type fakeGateway struct {
	mu         sync.Mutex
	asked      []*http.Request
	answers    []string
	refuse     int
	refuseLogs int
	after      func(asked int)
	hosts      []string
	deploys    map[string]string
	idps       map[string]string
	apps       string
	resources  string
	network    string
	summary    string
	paths      map[string]string
	streams    []reply
	slow       time.Duration
	asking     func()
}

type reply struct {
	status int
	body   string
}

func servedBy(gateways ...*fakeGateway) cloud.Cloud {
	home := example
	home.Regions = append([]cloud.Region{}, example.Regions...)
	for i, g := range gateways {
		server := httptest.NewServer(http.HandlerFunc(g.serve))
		DeferCleanup(server.Close)
		home.Regions[i].Gateway = server.URL
	}
	return home
}

func signInTools() string {
	bin := GinkgoT().TempDir()
	GinkgoT().Setenv("PATH", bin)
	tool(bin, "cloudflared", `[ "$1 $2" = "access token" ] && echo access-jwt`)
	tool(bin, "kubectl-oidc_login", `echo '{"kind":"ExecCredential","status":{"token":"id-token"}}'`)
	return bin
}

func tool(bin, name, script string) {
	GinkgoHelper()
	Expect(os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755)).To(Succeed())
}

func (g *fakeGateway) serve(w http.ResponseWriter, r *http.Request) {
	refused := g.refuse
	if strings.HasPrefix(r.URL.Path, "/v1/logs") {
		refused = cmp.Or(g.refuse, g.refuseLogs)
	}
	if refused == 0 && g.answer(w, r) {
		return
	}
	asked := g.record(r)
	if g.after != nil {
		defer g.after(asked)
	}
	if refused != 0 {
		http.Error(w, "dev@example.test may not read logs in prod-acme", refused)
		return
	}
	if r.URL.Path == "/v1/logs/stream" {
		g.stream(w, r, asked)
		return
	}
	g.mu.Lock()
	answer := `{"entries":[]}`
	if len(g.answers) > 0 {
		answer, g.answers = g.answers[0], g.answers[1:]
	}
	g.mu.Unlock()
	_, _ = w.Write([]byte(answer))
}

func (g *fakeGateway) record(r *http.Request) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.asked = append(g.asked, r)
	return len(g.asked)
}

func (g *fakeGateway) answer(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	if body, ok := g.paths[path]; ok {
		g.record(r)
		_, _ = w.Write([]byte(body))
		return true
	}
	switch {
	case path == "/v1/apps":
		g.record(r)
		_, _ = w.Write([]byte(cmp.Or(g.apps, `{"apps":[]}`)))
	case path == "/v1/logs/containers":
		g.record(r)
		_, _ = w.Write([]byte(`{"containers":["api","nginx"]}`))
	case strings.HasSuffix(path, "/resources"):
		g.record(r)
		_, _ = w.Write([]byte(cmp.Or(g.resources, `{"environments":[]}`)))
	case strings.HasSuffix(path, "/summary"):
		g.record(r)
		time.Sleep(g.slow)
		_, _ = w.Write([]byte(g.summary))
	case strings.HasSuffix(path, "/network"):
		g.record(r)
		_, _ = w.Write([]byte(g.network))
	case strings.HasPrefix(path, "/v1/apps/"):
		g.environments(w, strings.TrimPrefix(path, "/v1/apps/"))
	default:
		return false
	}
	return true
}

func (g *fakeGateway) environments(w http.ResponseWriter, app string) {
	time.Sleep(g.slow)
	if g.asking != nil {
		g.asking()
	}
	environments := []string{}
	for _, env := range g.hosts {
		url := ""
		if env != "ci" {
			url = fmt.Sprintf(`,"url":"https://%s.%s.test"`, env, app)
		}
		if deploy, ok := g.deploys[env]; ok {
			url += `,"deploy":` + deploy
		}
		if idp, ok := g.idps[env]; ok {
			url += fmt.Sprintf(`,"idp":{"namespace":%q}`, idp)
		}
		environments = append(environments, fmt.Sprintf(`{"name":%q,"namespace":"%s-%s"%s}`, env, env, app, url))
	}
	_, _ = fmt.Fprintf(w, `{"environments":[%s]}`, strings.Join(environments, ","))
}

func (g *fakeGateway) stream(w http.ResponseWriter, r *http.Request, asked int) {
	g.mu.Lock()
	if len(g.streams) == 0 {
		g.mu.Unlock()
		if g.after != nil {
			g.after(asked)
		}
		<-r.Context().Done()
		return
	}
	var next reply
	next, g.streams = g.streams[0], g.streams[1:]
	g.mu.Unlock()
	if next.status != 0 {
		http.Error(w, next.body, next.status)
		return
	}
	_, _ = w.Write([]byte(next.body))
}
