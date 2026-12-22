package proxmox

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCheckPermissions(t *testing.T) {
	const all = `"VM.Audit": 1, "VM.PowerMgmt": 1, "VM.Snapshot.Rollback": 1, "VM.GuestAgent.FileWrite": 1`

	tests := []struct {
		name        string
		status      int
		body        string
		wantMissing []string
		wantError   bool
	}{
		{name: "les quatre droits", body: `{"data": {"/vms/134": {` + all + `}}}`},
		{
			name: "droits accordés sans transmission aux sous-dossiers : ils comptent",
			body: `{"data": {"/vms/134": {` + strings.ReplaceAll(all, "1", "0") + `}}}`,
		},
		{
			name:        "deux droits manquent : citer ces deux-là",
			body:        `{"data": {"/vms/134": {"VM.Audit": 1, "VM.PowerMgmt": 1}}}`,
			wantMissing: []string{"VM.Snapshot.Rollback", "VM.GuestAgent.FileWrite"},
			wantError:   true,
		},
		{
			name:        "droits sur une autre VM seulement",
			body:        `{"data": {"/vms/135": {` + all + `}}}`,
			wantMissing: []string{"VM.Audit", "VM.PowerMgmt", "VM.Snapshot.Rollback", "VM.GuestAgent.FileWrite"},
			wantError:   true,
		},
		{name: "accès refusé", status: http.StatusForbidden, body: `{"data": {"/vms/134": {` + all + `}}}`, wantError: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api2/json/access/permissions" || r.URL.Query().Get("path") != "/vms/134" {
					t.Errorf("appel inattendu : %s %s", r.Method, r.URL)
				}
				if got := r.Header.Get("Authorization"); got != "PVEAPIToken="+testToken {
					t.Errorf("en-tête Authorization %q", got)
				}
				if test.status != 0 {
					w.WriteHeader(test.status)
				}
				io.WriteString(w, test.body)
			})
			err := client.CheckPermissions(context.Background(), 134)
			if (err != nil) != test.wantError {
				t.Fatalf("erreur obtenue : %v, erreur attendue : %t", err, test.wantError)
			}
			for _, privilege := range privileges {
				cited := err != nil && strings.Contains(err.Error(), privilege)
				if expected := strings.Contains(strings.Join(test.wantMissing, " "), privilege); cited != expected {
					t.Errorf("%s cité : %t, attendu : %t, dans %v", privilege, cited, expected, err)
				}
			}
		})
	}
}
