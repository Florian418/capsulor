package proxmox

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testToken = "capsulor@pve!test=jeton-de-test"

// newTestClient relie un client à un faux Proxmox, qui répond avec handler.
func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return New(server.URL, "mon-noeud", testToken, http.DefaultTransport)
}

func TestStateRequest(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("méthode %s, attendu GET", r.Method)
		}
		if want := "/api2/json/nodes/mon-noeud/qemu/134/status/current"; r.URL.Path != want {
			t.Errorf("chemin %s, attendu %s", r.URL.Path, want)
		}
		if got := r.Header.Get("Authorization"); got != "PVEAPIToken="+testToken {
			t.Errorf("en-tête Authorization %q", got)
		}
		io.WriteString(w, `{"data": {"status": "stopped", "uptime": 0}}`)
	})
	if _, err := client.State(context.Background(), 134); err != nil {
		t.Fatal(err)
	}
}

func TestState(t *testing.T) {
	tests := []struct {
		name string
		body string
		want State
	}{
		{
			name: "VM éteinte",
			body: `{"data": {"vmid": 134, "name": "runner", "status": "stopped", "uptime": 0}}`,
			want: State{},
		},
		{
			name: "VM allumée depuis 90 secondes",
			body: `{"data": {"vmid": 134, "name": "runner", "status": "running", "uptime": 90}}`,
			want: State{PoweredOn: true, Uptime: 90 * time.Second},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, test.body)
			})
			got, err := client.State(context.Background(), 134)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Errorf("obtenu %+v, attendu %+v", got, test.want)
			}
		})
	}
}

// Une réponse douteuse doit donner une erreur : « éteinte » par défaut ferait croire la capsule libre (R7).
func TestStateErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "accès refusé", status: http.StatusForbidden, body: `{"data": {"status": "stopped", "uptime": 0}}`},
		{name: "VM inexistante", status: http.StatusInternalServerError, body: `{"data": null}`},
		{name: "réponse sans données", status: http.StatusOK, body: `{"data": null}`},
		{name: "réponse coupée", status: http.StatusOK, body: `{"data": {"status": "stopped", "uptime": 0}`},
		{name: "état inconnu", status: http.StatusOK, body: `{"data": {"status": "autre", "uptime": 0}}`},
		{name: "VM allumée, durée absente", status: http.StatusOK, body: `{"data": {"status": "running"}}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				io.WriteString(w, test.body)
			})
			got, err := client.State(context.Background(), 134)
			if err == nil {
				t.Fatalf("aucune erreur, obtenu %+v", got)
			}
			if strings.Contains(err.Error(), "jeton-de-test") {
				t.Errorf("le jeton apparaît dans l'erreur : %v", err)
			}
		})
	}
}

func TestStateRefusesRedirect(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ailleurs" {
			t.Error("redirection suivie : le jeton est parti à une autre adresse")
			return
		}
		http.Redirect(w, r, "/ailleurs", http.StatusFound)
	})
	if _, err := client.State(context.Background(), 134); err == nil {
		t.Error("aucune erreur pour une redirection")
	}
}

func TestStateProxmoxDown(t *testing.T) {
	client := New("http://127.0.0.1:0", "mon-noeud", testToken, http.DefaultTransport)
	if _, err := client.State(context.Background(), 134); err == nil {
		t.Error("aucune erreur alors que Proxmox est injoignable")
	}
}
