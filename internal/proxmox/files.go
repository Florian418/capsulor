package proxmox

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// WriteFile writes a file in a powered-on VM, through its agent. An error does not prove that nothing was
// written.
func (c *Client) WriteFile(ctx context.Context, vmid int, path, content string) error {
	form := url.Values{"file": {path}, "content": {content}}
	if err := c.call(ctx, http.MethodPost, fmt.Sprintf("/qemu/%d/agent/file-write", vmid), form, nil); err != nil {
		return fmt.Errorf("writing %s in VM %d: %w", path, vmid, err)
	}
	return nil
}
