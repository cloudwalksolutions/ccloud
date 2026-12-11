package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	clientauthentication "k8s.io/client-go/pkg/apis/clientauthentication/v1"

	"github.com/cloudwalksolutions/ccloud/internal/app"
	"github.com/cloudwalksolutions/ccloud/internal/cloud"
	"github.com/cloudwalksolutions/ccloud/internal/gateway"
)

type session struct {
	gateways     sync.Map
	environments sync.Map
	prompts      sync.Mutex
	id           string
}

type sessionKey struct{}

func withSession(ctx context.Context) context.Context {
	return context.WithValue(ctx, sessionKey{}, &session{})
}

func sessionOf(c *cobra.Command) *session {
	return c.Context().Value(sessionKey{}).(*session)
}

func (s *session) gateway(c *cobra.Command, home cloud.Cloud, region cloud.Region) (gateway.Gateway, error) {
	if signedIn, ok := s.gateways.Load(region.Name); ok {
		return signedIn.(gateway.Gateway), nil
	}
	address, err := url.Parse(region.Gateway)
	if err != nil {
		return gateway.Gateway{}, fmt.Errorf("%s's gateway %q is not a URL: %w", region.Name, region.Gateway, err)
	}
	access, err := s.accessToken(c, region, address)
	if err != nil {
		return gateway.Gateway{}, err
	}
	id, err := s.idToken(c, home)
	if err != nil {
		return gateway.Gateway{}, err
	}
	signedIn := gateway.Gateway{URL: address, AccessToken: access, IDToken: id, Timeout: home.GatewayTimeout}
	s.gateways.Store(region.Name, signedIn)
	return signedIn, nil
}

func (s *session) environmentsOf(c *cobra.Command, home cloud.Cloud, region cloud.Region, named string) ([]app.Environment, error) {
	key := region.Name + "/" + named
	if found, ok := s.environments.Load(key); ok {
		return slices.Clone(found.([]app.Environment)), nil
	}
	signedIn, err := s.gateway(c, home, region)
	var found []app.Environment
	if err == nil {
		found, err = signedIn.Environments(c.Context(), named)
	}
	if err == nil {
		s.environments.Store(key, slices.Clone(found))
	}
	return found, err
}

func (s *session) forget(region cloud.Region) {
	s.gateways.Delete(region.Name)
	s.prompts.Lock()
	defer s.prompts.Unlock()
	s.id = ""
}

func (s *session) idToken(c *cobra.Command, home cloud.Cloud) (string, error) {
	s.prompts.Lock()
	defer s.prompts.Unlock()
	if s.id != "" {
		return s.id, nil
	}
	s.id = oidcToken(c, home, c.ErrOrStderr())
	if s.id == "" {
		return "", fmt.Errorf("signing in to %s failed", home.Issuer)
	}
	return s.id, nil
}

func oidcToken(c *cobra.Command, home cloud.Cloud, stderr io.Writer, extra ...string) string {
	oidc := exec.CommandContext(c.Context(), "kubectl-oidc_login", append(oidcArgs(home), extra...)...)
	oidc.Stderr = stderr
	credential, err := oidc.Output()
	var exchanged clientauthentication.ExecCredential
	if err != nil || json.Unmarshal(credential, &exchanged) != nil || exchanged.Status == nil {
		return ""
	}
	return exchanged.Status.Token
}

func (s *session) accessToken(c *cobra.Command, region cloud.Region, address *url.URL) (string, error) {
	token := func() (string, error) { return accessToken(c, region.Gateway) }
	if signedIn, err := token(); err == nil && signedIn != "" {
		return signedIn, nil
	}
	if err := reach(c.Context(), address); err != nil {
		return "", err
	}
	s.prompts.Lock()
	defer s.prompts.Unlock()
	login := exec.CommandContext(c.Context(), "cloudflared", "access", "login", "--quiet", region.Gateway)
	login.Stdout, login.Stderr = c.ErrOrStderr(), c.ErrOrStderr()
	if err := login.Run(); err != nil {
		return "", fmt.Errorf("signing in to %s through Cloudflare Access: %w", region.Gateway, err)
	}
	return token()
}

func accessToken(c *cobra.Command, app string) (string, error) {
	out, err := exec.CommandContext(c.Context(), "cloudflared", "access", "token", "--app="+app).Output()
	return strings.TrimSpace(string(out)), err
}

func reach(ctx context.Context, address *url.URL) error {
	port := address.Port()
	if port == "" {
		port = "443"
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(address.Hostname(), port))
	if err != nil {
		return fmt.Errorf("can't reach %s: %w", address.Hostname(), err)
	}
	return conn.Close()
}
