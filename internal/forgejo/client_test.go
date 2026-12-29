package forgejo

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/Florian418/capsulor/internal/decision"
)

const testToken = "jeton-de-test"

// newTestClient relie un client à un faux Forgejo, qui répond avec handler.
func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return New(server.URL, "mon-organisation", testToken, http.DefaultTransport)
}

func TestAttemptsRequest(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("méthode %s, attendu GET", r.Method)
		}
		if want := "/api/v1/orgs/mon-organisation/actions/runners/jobs"; r.URL.Path != want {
			t.Errorf("chemin %s, attendu %s", r.URL.Path, want)
		}
		if got := r.Header.Get("Authorization"); got != "token "+testToken {
			t.Errorf("en-tête Authorization %q", got)
		}
		io.WriteString(w, "null")
	})
	if _, err := client.Attempts(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestAttempts(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []decision.Attempt
	}{
		{
			name: "aucun job : Forgejo répond null",
			body: `null`,
		},
		{
			name: "un job en attente et un job en cours",
			body: `[
				{"id": 12, "attempt": 1, "handle": "handle-b", "repo_id": 3, "runs_on": ["docker", "arm"], "status": "waiting"},
				{"id": 11, "attempt": 1, "handle": "handle-a", "repo_id": 3, "runs_on": ["docker"], "status": "running"}
			]`,
			want: []decision.Attempt{
				{ID: 12, Handle: "handle-b", Status: decision.Waiting, Labels: []string{"docker", "arm"}},
				{ID: 11, Handle: "handle-a", Status: decision.Running, Labels: []string{"docker"}},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, test.body)
			})
			got, err := client.Attempts(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("obtenu %+v, attendu %+v", got, test.want)
			}
		})
	}
}

// Une réponse douteuse doit donner une erreur : une liste vide voudrait dire « aucun job » (R7).
func TestAttemptsErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "accès refusé", status: http.StatusForbidden, body: `null`},
		{name: "panne de Forgejo", status: http.StatusInternalServerError, body: `[]`},
		{name: "page HTML à la place du JSON", status: http.StatusOK, body: `<html></html>`},
		{name: "réponse vide", status: http.StatusOK, body: ``},
		{name: "réponse coupée", status: http.StatusOK, body: `[{"id": 12, "handle": "handle-b"`},
		{name: "job sans handle", status: http.StatusOK, body: `[{"id": 12, "status": "waiting"}]`},
		{name: "job sans id", status: http.StatusOK, body: `[{"handle": "handle-b", "status": "waiting"}]`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				io.WriteString(w, test.body)
			})
			got, err := client.Attempts(context.Background())
			if err == nil {
				t.Fatalf("aucune erreur, obtenu %+v", got)
			}
			if strings.Contains(err.Error(), testToken) {
				t.Errorf("le jeton apparaît dans l'erreur : %v", err)
			}
		})
	}
}

func TestAttemptsForgejoDown(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	client := New(server.URL, "mon-organisation", testToken, http.DefaultTransport)
	if _, err := client.Attempts(context.Background()); err == nil {
		t.Error("aucune erreur alors que Forgejo est éteint")
	}
}

func TestAttemptsHidesInvalidToken(t *testing.T) {
	client := New("http://127.0.0.1", "mon-organisation", testToken+"\n", http.DefaultTransport)
	_, err := client.Attempts(context.Background())
	if err == nil {
		t.Fatal("aucune erreur pour un jeton contenant un retour à la ligne")
	}
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("le jeton apparaît dans l'erreur : %v", err)
	}
}

func TestAttemptsRefusesRedirect(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ailleurs" {
			t.Error("redirection suivie : le jeton est parti à une autre adresse")
			io.WriteString(w, "null")
			return
		}
		http.Redirect(w, r, "/ailleurs", http.StatusFound)
	})
	if _, err := client.Attempts(context.Background()); err == nil {
		t.Error("aucune erreur pour une redirection")
	}
}
