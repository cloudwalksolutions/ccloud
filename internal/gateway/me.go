package gateway

import "context"

type Caller struct {
	Email  string `json:"email"`
	GitHub string `json:"github"`
}

func (g Gateway) Me(ctx context.Context) (Caller, error) {
	var caller Caller
	err := g.get(ctx, "/v1/me", nil, "who you are", &caller)
	return caller, err
}
