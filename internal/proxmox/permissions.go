package proxmox

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// privileges sont les droits nécessaires sur chaque capsule.
var privileges = []string{"VM.Audit", "VM.PowerMgmt", "VM.Snapshot.Rollback", "VM.GuestAgent.FileWrite"}

// CheckPermissions vérifie que le jeton a tous les droits nécessaires sur une VM, sans rien modifier.
func (c *Client) CheckPermissions(ctx context.Context, vmid int) error {
	path := fmt.Sprintf("/vms/%d", vmid)
	// Le nombre associé à un droit dit s'il se transmet aux chemins plus bas : sa présence suffit.
	var granted map[string]map[string]int
	address := c.apiURL + "/access/permissions?path=" + url.QueryEscape(path)
	if err := c.callURL(ctx, http.MethodGet, address, nil, &granted); err != nil {
		return fmt.Errorf("lecture des droits sur la VM %d : %w", vmid, err)
	}

	var missing []string
	for _, privilege := range privileges {
		if _, exists := granted[path][privilege]; !exists {
			missing = append(missing, privilege)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("droits manquants du jeton sur la VM %d : %s", vmid, strings.Join(missing, ", "))
	}
	return nil
}
