package proxmox

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

const (
	defaultPollInterval = 500 * time.Millisecond
	defaultTaskTimeout  = 2 * time.Minute
)

// Rollback ramène une VM à un instantané. Sans erreur, le retour est terminé et réussi.
func (c *Client) Rollback(ctx context.Context, vmid int, snapshot string) error {
	path := fmt.Sprintf("/qemu/%d/snapshot/%s/rollback", vmid, url.PathEscape(snapshot))
	if err := c.runTask(ctx, path); err != nil {
		return fmt.Errorf("retour de la VM %d à l'instantané %s : %w", vmid, snapshot, err)
	}
	return nil
}

// Start allume une VM. Sans erreur, elle est allumée, mais son système démarre encore.
func (c *Client) Start(ctx context.Context, vmid int) error {
	if err := c.runTask(ctx, fmt.Sprintf("/qemu/%d/status/start", vmid)); err != nil {
		return fmt.Errorf("allumage de la VM %d : %w", vmid, err)
	}
	return nil
}

// Stop éteint une VM tout de suite, sans prévenir son système.
func (c *Client) Stop(ctx context.Context, vmid int) error {
	if err := c.runTask(ctx, fmt.Sprintf("/qemu/%d/status/stop", vmid)); err != nil {
		return fmt.Errorf("arrêt de la VM %d : %w", vmid, err)
	}
	return nil
}

// runTask demande une action et attend sa fin : Proxmox répond aussitôt par un numéro de tâche, avant
// d'avoir agi.
func (c *Client) runTask(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, c.taskTimeout)
	defer cancel()

	var upid string
	if err := c.call(ctx, http.MethodPost, path, nil, &upid); err != nil {
		return err
	}
	if upid == "" {
		return errors.New("numéro de tâche absent")
	}

	for {
		var task struct {
			Status     string `json:"status"`
			ExitStatus string `json:"exitstatus"`
		}
		if err := c.call(ctx, http.MethodGet, "/tasks/"+url.PathEscape(upid)+"/status", nil, &task); err != nil {
			return fmt.Errorf("suivi de la tâche : %w", err)
		}
		if task.Status == "stopped" {
			if task.ExitStatus != "OK" {
				return fmt.Errorf("tâche en échec : %q", task.ExitStatus)
			}
			return nil
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("tâche toujours en cours : %w", ctx.Err())
		case <-time.After(c.pollInterval):
		}
	}
}
