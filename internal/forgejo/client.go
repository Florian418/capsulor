// Package forgejo lit et modifie les runners et les jobs d'une organisation, par l'API de Forgejo.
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
	response, err := c.send(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	return response.Header, decode(response, http.StatusOK, target)
}

// send envoie une requête avec le jeton. L'appelant ferme le corps de la réponse.
func (c *Client) send(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "token "+c.token)
	request.Header.Set("Content-Type", "application/json")
	return c.http.Do(request)
}

// decode vérifie le code de la réponse, puis range son JSON dans target.
func decode(response *http.Response, wantStatus int, target any) error {
	if response.StatusCode != wantStatus {
		return unexpectedStatus(response)
	}
	return json.NewDecoder(response.Body).Decode(target)
}

func unexpectedStatus(response *http.Response) error {
	return fmt.Errorf("réponse inattendue de Forgejo : %s", response.Status)
}
