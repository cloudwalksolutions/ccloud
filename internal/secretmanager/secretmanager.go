package secretmanager

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type Client struct {
	URL, Token string
}

type StatusError struct {
	Code int
}

func (e StatusError) Error() string { return fmt.Sprintf("secret manager answered %d", e.Code) }

type version struct {
	Payload struct {
		Data []byte `json:"data"`
	} `json:"payload"`
}

func (c Client) Access(ctx context.Context, project, name string) (string, error) {
	var latest version
	err := c.call(ctx, http.MethodGet, c.secret(project, name)+"/versions/latest:access", nil, &latest)
	return string(latest.Payload.Data), err
}

func (c Client) Exists(ctx context.Context, project, name string) (bool, error) {
	err := c.call(ctx, http.MethodGet, c.secret(project, name), nil, &struct{}{})
	if err == (StatusError{Code: http.StatusNotFound}) {
		return false, nil
	}
	return err == nil, err
}

func (c Client) AddVersion(ctx context.Context, project, name, value string) error {
	var added version
	added.Payload.Data = []byte(value)
	body, _ := json.Marshal(added)
	return c.call(ctx, http.MethodPost, c.secret(project, name)+":addVersion", bytes.NewReader(body), &struct{}{})
}

func (c Client) secret(project, name string) string {
	return fmt.Sprintf("%s/v1/projects/%s/secrets/%s", c.URL, project, name)
}

func (c Client) call(ctx context.Context, method, url string, body io.Reader, into any) error {
	request, err := http.NewRequestWithContext(ctx, method, url, body)
	var response *http.Response
	if err == nil {
		request.Header.Set("Authorization", "Bearer "+c.Token)
		request.Header.Set("Content-Type", "application/json")
		response, err = http.DefaultClient.Do(request)
	}
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return StatusError{Code: response.StatusCode}
	}
	return json.NewDecoder(response.Body).Decode(into)
}
