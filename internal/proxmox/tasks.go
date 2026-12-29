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

// Rollback returns a VM to a snapshot. Without an error, the rollback is finished and successful.
func (c *Client) Rollback(ctx context.Context, vmid int, snapshot string) error {
	path := fmt.Sprintf("/qemu/%d/snapshot/%s/rollback", vmid, url.PathEscape(snapshot))
	if err := c.runTask(ctx, path); err != nil {
		return fmt.Errorf("rolling back VM %d to snapshot %s: %w", vmid, snapshot, err)
	}
	return nil
}

// Start powers on a VM. Without an error, it is powered on, but its system is still booting.
func (c *Client) Start(ctx context.Context, vmid int) error {
	if err := c.runTask(ctx, fmt.Sprintf("/qemu/%d/status/start", vmid)); err != nil {
		return fmt.Errorf("powering on VM %d: %w", vmid, err)
	}
	return nil
}

// Stop powers off a VM at once, without warning its system.
func (c *Client) Stop(ctx context.Context, vmid int) error {
	if err := c.runTask(ctx, fmt.Sprintf("/qemu/%d/status/stop", vmid)); err != nil {
		return fmt.Errorf("stopping VM %d: %w", vmid, err)
	}
	return nil
}

// runTask requests an action and waits for its end: Proxmox answers at once with a task ID, before it has
// acted.
func (c *Client) runTask(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, c.taskTimeout)
	defer cancel()

	var upid string
	if err := c.call(ctx, http.MethodPost, path, nil, &upid); err != nil {
		return err
	}
	if upid == "" {
		return errors.New("missing task ID")
	}

	for {
		var task struct {
			Status     string `json:"status"`
			ExitStatus string `json:"exitstatus"`
		}
		if err := c.call(ctx, http.MethodGet, "/tasks/"+url.PathEscape(upid)+"/status", nil, &task); err != nil {
			return fmt.Errorf("following the task: %w", err)
		}
		if task.Status == "stopped" {
			if task.ExitStatus != "OK" {
				return fmt.Errorf("task failed: %q", task.ExitStatus)
			}
			return nil
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("task still running: %w", ctx.Err())
		case <-time.After(c.pollInterval):
		}
	}
}
