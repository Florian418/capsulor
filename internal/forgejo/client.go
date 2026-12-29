// Package forgejo reads and changes the runners and jobs of an organization through the Forgejo API.
package forgejo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/Florian418/capsulor/internal/decision"
)

// requestTimeout limits each call, response included: a stuck Forgejo must not block Capsulor.
const requestTimeout = 30 * time.Second

// Client talks to a Forgejo instance on behalf of a single organization.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// New prepares a client. transport carries the TLS settings.
func New(address, organization, token string, transport http.RoundTripper) *Client {
	return &Client{
		baseURL: address + "/api/v1/orgs/" + url.PathEscape(organization) + "/actions/runners",
		token:   token,
		http: &http.Client{
			Transport: transport,
			Timeout:   requestTimeout,
			// Following a redirect would send the token to another address.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// job holds the useful fields of a Forgejo response.
type job struct {
	ID     int64    `json:"id"`
	Handle string   `json:"handle"`
	Status string   `json:"status"`
	RunsOn []string `json:"runs_on"`
}

// Attempts returns the waiting or running attempts. A response that makes no sense is an error, never an
// empty list.
func (c *Client) Attempts(ctx context.Context) ([]decision.Attempt, error) {
	var jobs []job
	if _, err := c.get(ctx, "/jobs", &jobs); err != nil {
		return nil, fmt.Errorf("reading jobs: %w", err)
	}

	var attempts []decision.Attempt
	for _, job := range jobs {
		if job.ID == 0 || job.Handle == "" {
			return nil, errors.New("reading jobs: missing id or handle")
		}
		attempts = append(attempts, decision.Attempt{
			ID:     job.ID,
			Handle: job.Handle,
			Status: decision.AttemptStatus(job.Status),
			Labels: job.RunsOn,
		})
	}
	return attempts, nil
}

// get reads an API address, stores the JSON response in target and returns the headers.
func (c *Client) get(ctx context.Context, path string, target any) (http.Header, error) {
	response, err := c.send(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	return response.Header, decode(response, http.StatusOK, target)
}

// send sends a request with the token. The caller closes the response body.
func (c *Client) send(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "token "+c.token)
	request.Header.Set("Content-Type", "application/json")
	return c.http.Do(request)
}

// decode checks the status code of the response, then stores its JSON in target.
func decode(response *http.Response, wantStatus int, target any) error {
	if response.StatusCode != wantStatus {
		return unexpectedStatus(response)
	}
	return json.NewDecoder(response.Body).Decode(target)
}

func unexpectedStatus(response *http.Response) error {
	return fmt.Errorf("unexpected response from Forgejo: %s", response.Status)
}
