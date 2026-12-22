// Package forgejo lit et modifie les runners et les jobs d'une organisation, par l'API de Forgejo.
package forgejo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"capsulor/internal/decision"
)

// requestTimeout borne chaque appel, réponse comprise : un Forgejo bloqué ne doit pas bloquer Capsulor.
const requestTimeout = 30 * time.Second

// Client parle à une instance de Forgejo, au nom d'une seule organisation.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// New prépare un client. transport porte les réglages TLS.
func New(address, organization, token string, transport http.RoundTripper) *Client {
	return &Client{
		baseURL: address + "/api/v1/orgs/" + url.PathEscape(organization) + "/actions/runners",
		token:   token,
		http: &http.Client{
			Transport: transport,
			Timeout:   requestTimeout,
			// Suivre une redirection enverrait le jeton à une autre adresse.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// job reprend les champs utiles d'une réponse de Forgejo.
type job struct {
	ID     int64    `json:"id"`
	Handle string   `json:"handle"`
	Status string   `json:"status"`
	RunsOn []string `json:"runs_on"`
}

// Attempts donne les tentatives en attente ou en cours. Une réponse incompréhensible est une erreur,
// jamais une liste vide.
func (c *Client) Attempts(ctx context.Context) ([]decision.Attempt, error) {
	var jobs []job
	if _, err := c.get(ctx, "/jobs", &jobs); err != nil {
		return nil, fmt.Errorf("lecture des jobs : %w", err)
	}

	var attempts []decision.Attempt
	for _, job := range jobs {
		if job.ID == 0 || job.Handle == "" {
			return nil, errors.New("lecture des jobs : id ou handle absent")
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

// get lit une adresse de l'API, range la réponse JSON dans target et rend les en-têtes.
func (c *Client) get(ctx context.Context, path string, target any) (http.Header, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "token "+c.token)

	response, err := c.http.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("réponse inattendue de Forgejo : %s", response.Status)
	}
	return response.Header, json.NewDecoder(response.Body).Decode(target)
}
