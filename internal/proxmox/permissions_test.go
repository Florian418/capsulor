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
		{name: "all four privileges", body: `{"data": {"/vms/134": {` + all + `}}}`},
		{
			name: "privileges granted without propagation to lower paths: they count",
			body: `{"data": {"/vms/134": {` + strings.ReplaceAll(all, "1", "0") + `}}}`,
		},
		{
			name:        "two privileges missing: mention those two",
			body:        `{"data": {"/vms/134": {"VM.Audit": 1, "VM.PowerMgmt": 1}}}`,
			wantMissing: []string{"VM.Snapshot.Rollback", "VM.GuestAgent.FileWrite"},
			wantError:   true,
		},
		{
			name:        "privileges on another VM only",
			body:        `{"data": {"/vms/135": {` + all + `}}}`,
			wantMissing: []string{"VM.Audit", "VM.PowerMgmt", "VM.Snapshot.Rollback", "VM.GuestAgent.FileWrite"},
			wantError:   true,
		},
		{name: "access denied", status: http.StatusForbidden, body: `{"data": {"/vms/134": {` + all + `}}}`, wantError: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api2/json/access/permissions" || r.URL.Query().Get("path") != "/vms/134" {
					t.Errorf("unexpected call: %s %s", r.Method, r.URL)
				}
				if got := r.Header.Get("Authorization"); got != "PVEAPIToken="+testToken {
					t.Errorf("Authorization header %q", got)
				}
				if test.status != 0 {
					w.WriteHeader(test.status)
				}
				io.WriteString(w, test.body)
			})
			err := client.CheckPermissions(context.Background(), 134)
			if (err != nil) != test.wantError {
				t.Fatalf("got error: %v, want an error: %t", err, test.wantError)
			}
			for _, privilege := range privileges {
				cited := err != nil && strings.Contains(err.Error(), privilege)
				if expected := strings.Contains(strings.Join(test.wantMissing, " "), privilege); cited != expected {
					t.Errorf("%s mentioned: %t, want: %t, in %v", privilege, cited, expected, err)
				}
			}
		})
	}
}
