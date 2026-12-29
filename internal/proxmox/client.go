// Package proxmox controls the VMs of a node through the Proxmox VE API.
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

// requestTimeout limits each call, response included: a stuck Proxmox must not block Capsulor.
const requestTimeout = 30 * time.Second

// Client talks to a Proxmox node.
type Client struct {
	apiURL  string
	nodeURL string
	token   string
	http    *http.Client

	pollInterval time.Duration // pause between two reads of a task
	taskTimeout  time.Duration // maximum duration of a task
}

// New prepares a client. token looks like user@realm!name=secret; transport carries the TLS settings.
func New(address, node, token string, transport http.RoundTripper) *Client {
	return &Client{
		apiURL:  address + "/api2/json",
		nodeURL: address + "/api2/json/nodes/" + url.PathEscape(node),
		token:   token,
		http: &http.Client{
			Transport: transport,
			Timeout:   requestTimeout,
			// Following a redirect would send the token to another address.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		pollInterval: defaultPollInterval,
		taskTimeout:  defaultTaskTimeout,
	}
}

// State is the state of a VM.
type State struct {
	PoweredOn bool
	Uptime    time.Duration // time since power-on
}

// State reads the state of a VM. A response that makes no sense is an error, never "powered off".
func (c *Client) State(ctx context.Context, vmid int) (State, error) {
	var current struct {
		Status string `json:"status"`
		Uptime *int64 `json:"uptime"` // in seconds; nil if Proxmox does not give it
	}
	if err := c.call(ctx, http.MethodGet, fmt.Sprintf("/qemu/%d/status/current", vmid), nil, &current); err != nil {
		return State{}, fmt.Errorf("state of VM %d: %w", vmid, err)
	}

	switch current.Status {
	case "stopped":
		return State{}, nil
	case "running":
		if current.Uptime == nil {
			return State{}, fmt.Errorf("state of VM %d: missing uptime", vmid)
		}
		return State{PoweredOn: true, Uptime: time.Duration(*current.Uptime) * time.Second}, nil
	default:
		return State{}, fmt.Errorf("state of VM %d: unknown value %q", vmid, current.Status)
	}
}

// call runs callURL for a path of the node.
func (c *Client) call(ctx context.Context, method, path string, form url.Values, target any) error {
	return c.callURL(ctx, method, c.nodeURL+path, form, target)
}

// callURL calls the API and stores the response in target. Proxmox puts it in a "data" field.
// form holds the parameters to send, nil if there are none; target is nil if the response does not matter.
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
		// Proxmox's message could repeat a parameter, and therefore a token.
		return fmt.Errorf("unexpected response from Proxmox: code %d", response.StatusCode)
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected response from Proxmox: %s", response.Status)
	}
	if target == nil {
		return nil
	}
	return json.NewDecoder(response.Body).Decode(&struct {
		Data any `json:"data"`
	}{Data: target})
}
