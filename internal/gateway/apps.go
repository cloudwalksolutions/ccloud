package gateway

import (
	"context"

	"github.com/cloudwalksolutions/ccloud/internal/app"
)

type App struct {
	Name         string            `json:"name"`
	Repo         string            `json:"repo"`
	Kind         string            `json:"kind"`
	Tenant       string            `json:"tenant"`
	Environments []app.Environment `json:"environments"`
}

func (g Gateway) Apps(ctx context.Context) ([]App, error) {
	var answer struct {
		Apps []App `json:"apps"`
	}
	err := g.get(ctx, "/v1/apps", nil, "apps", &answer)
	return answer.Apps, err
}
