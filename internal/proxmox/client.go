// Package proxmox pilote les VM d'un nœud, par l'API de Proxmox VE.
package proxmox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// requestTimeout borne chaque appel, réponse comprise : un Proxmox bloqué ne doit pas bloquer Capsulor.
const requestTimeout = 30 * time.Second

// Client parle à un nœud de Proxmox.
type Client struct {
	baseURL string
	token   string
	http    *http.Client

	pollInterval time.Duration // pause entre deux lectures d'une tâche
	taskTimeout  time.Duration // durée maximale d'une tâche
}

// New prépare un client. token a la forme utilisateur@domaine!nom=secret ; transport porte les réglages TLS.
func New(address, node, token string, transport http.RoundTripper) *Client {
	return &Client{
		baseURL: address + "/api2/json/nodes/" + url.PathEscape(node),
		token:   token,
		http: &http.Client{
			Transport: transport,
			Timeout:   requestTimeout,
			// Suivre une redirection enverrait le jeton à une autre adresse.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		pollInterval: defaultPollInterval,
		taskTimeout:  defaultTaskTimeout,
	}
}

// State est l'état d'une VM.
type State struct {
	PoweredOn bool
	Uptime    time.Duration // temps écoulé depuis l'allumage
}

// State lit l'état d'une VM. Une réponse incompréhensible est une erreur, jamais « éteinte ».
func (c *Client) State(ctx context.Context, vmid int) (State, error) {
	var current struct {
		Status string `json:"status"`
		Uptime *int64 `json:"uptime"` // en secondes ; nil si Proxmox ne le donne pas
	}
	if err := c.call(ctx, http.MethodGet, fmt.Sprintf("/qemu/%d/status/current", vmid), &current); err != nil {
		return State{}, fmt.Errorf("état de la VM %d : %w", vmid, err)
	}

	switch current.Status {
	case "stopped":
		return State{}, nil
	case "running":
		if current.Uptime == nil {
			return State{}, fmt.Errorf("état de la VM %d : durée d'allumage absente", vmid)
		}
		return State{PoweredOn: true, Uptime: time.Duration(*current.Uptime) * time.Second}, nil
	default:
		return State{}, fmt.Errorf("état de la VM %d : valeur inconnue %q", vmid, current.Status)
	}
}

// call appelle l'API et range la réponse dans target. Proxmox la place dans un champ « data ».
func (c *Client) call(ctx context.Context, method, path string, target any) error {
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "PVEAPIToken="+c.token)

	response, err := c.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("réponse inattendue de Proxmox : %s", response.Status)
	}
	return json.NewDecoder(response.Body).Decode(&struct {
		Data any `json:"data"`
	}{Data: target})
}
