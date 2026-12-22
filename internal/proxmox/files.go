package proxmox

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// WriteFile écrit un fichier dans une VM allumée, par son agent. Une erreur ne prouve pas que rien n'a
// été écrit.
func (c *Client) WriteFile(ctx context.Context, vmid int, path, content string) error {
	form := url.Values{"file": {path}, "content": {content}}
	if err := c.call(ctx, http.MethodPost, fmt.Sprintf("/qemu/%d/agent/file-write", vmid), form, nil); err != nil {
		return fmt.Errorf("écriture de %s dans la VM %d : %w", path, vmid, err)
	}
	return nil
}
