package proxmox

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// privileges are the ones needed on each capsule.
var privileges = []string{"VM.Audit", "VM.PowerMgmt", "VM.Snapshot.Rollback", "VM.GuestAgent.FileWrite"}

// CheckPermissions verifies that the token has every privilege needed on a VM, without changing anything.
func (c *Client) CheckPermissions(ctx context.Context, vmid int) error {
	path := fmt.Sprintf("/vms/%d", vmid)
	// The number attached to a privilege tells whether it propagates to lower paths: its presence is enough.
	var granted map[string]map[string]int
	address := c.apiURL + "/access/permissions?path=" + url.QueryEscape(path)
	if err := c.callURL(ctx, http.MethodGet, address, nil, &granted); err != nil {
		return fmt.Errorf("reading privileges on VM %d: %w", vmid, err)
	}

	var missing []string
	for _, privilege := range privileges {
		if _, exists := granted[path][privilege]; !exists {
			missing = append(missing, privilege)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("the token lacks privileges on VM %d: %s", vmid, strings.Join(missing, ", "))
	}
	return nil
}
