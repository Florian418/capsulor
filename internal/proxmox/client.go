// Package proxmox pilote les VM d'un nœud, par l'API de Proxmox VE.
package proxmox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// requestTimeout borne chaque appel, réponse comprise : un Proxmox bloqué ne doit pas bloquer Capsulor.
const requestTimeout = 30 * time.Second

// Client parle à un nœud de Proxmox.
type Client struct {
	apiURL  string
	nodeURL string
	token   string
	http    *http.Client

	pollInterval time.Duration // pause entre deux lectures d'une tâche
	taskTimeout  time.Duration // durée maximale d'une tâche
}

// New prépare un client. token a la forme utilisateur@domaine!nom=secret ; transport porte les réglages TLS.
func New(address, node, token string, transport http.RoundTripper) *Client {
	return &Client{
		apiURL:  address + "/api2/json",
		nodeURL: address + "/api2/json/nodes/" + url.PathEscape(node),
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
	if err := c.call(ctx, http.MethodGet, fmt.Sprintf("/qemu/%d/status/current", vmid), nil, &current); err != nil {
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

// call appelle callURL pour un chemin du nœud.
func (c *Client) call(ctx context.Context, method, path string, form url.Values, target any) error {
	return c.callURL(ctx, method, c.nodeURL+path, form, target)
}

// callURL appelle l'API et range la réponse dans target. Proxmox la place dans un champ « data ».
// form contient les paramètres à envoyer, nil s'il n'y en a pas ; target est nil si la réponse n'intéresse pas.
func (c *Client) callURL(ctx context.Context, method, address string, form url.Values, target any) error {
	request, err := http.NewRequestWithContext(ctx, method, address, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "PVEAPIToken="+c.token)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	response, err := c.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK && form != nil {
		// Le message de Proxmox pourrait répéter un paramètre, donc un jeton.
		return fmt.Errorf("réponse inattendue de Proxmox : code %d", response.StatusCode)
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("réponse inattendue de Proxmox : %s", response.Status)
	}
	if target == nil {
		return nil
	}
	return json.NewDecoder(response.Body).Decode(&struct {
		Data any `json:"data"`
	}{Data: target})
}
