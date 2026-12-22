package forgejo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

const runnerToken = "jeton-du-runner"

func TestCreateRunner(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("méthode %s, attendu POST", r.Method)
		}
		if want := "/api/v1/orgs/mon-organisation/actions/runners"; r.URL.Path != want {
			t.Errorf("chemin %s, attendu %s", r.URL.Path, want)
		}
		if got := r.Header.Get("Authorization"); got != "token "+testToken {
			t.Errorf("en-tête Authorization %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("corps illisible : %v", err)
		}
		if body["name"] != "capsulor-capsule-1-handle-a" || body["ephemeral"] != true {
			t.Errorf("corps %v : nom ou ephemeral incorrect", body)
		}
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"id": 7, "uuid": "uuid-a", "token": "`+runnerToken+`"}`)
	})

	got, err := client.CreateRunner(context.Background(), "capsulor-capsule-1-handle-a")
	if err != nil {
		t.Fatal(err)
	}
	if want := (Registration{ID: 7, UUID: "uuid-a", Token: runnerToken}); got != want {
		t.Errorf("inscription différente de celle attendue : id %d, uuid %q", got.ID, got.UUID)
	}
}

func TestCreateRunnerErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "accès refusé", status: http.StatusForbidden, body: `{"id": 7, "uuid": "uuid-a", "token": "jeton-du-runner"}`},
		{name: "réponse coupée après le jeton", status: http.StatusCreated, body: `{"id": 7, "uuid": "uuid-a", "token": "jeton-du-runner"`},
		{name: "id absent", status: http.StatusCreated, body: `{"uuid": "uuid-a", "token": "jeton-du-runner"}`},
		{name: "uuid absent", status: http.StatusCreated, body: `{"id": 7, "token": "jeton-du-runner"}`},
		{name: "jeton absent", status: http.StatusCreated, body: `{"id": 7, "uuid": "uuid-a"}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				io.WriteString(w, test.body)
			})
			_, err := client.CreateRunner(context.Background(), "nom")
			if err == nil {
				t.Fatal("aucune erreur")
			}
			if strings.Contains(err.Error(), runnerToken) || strings.Contains(err.Error(), testToken) {
				t.Errorf("un jeton apparaît dans l'erreur : %v", err)
			}
		})
	}
}

// Écrire l'inscription dans un journal par mégarde ne doit pas révéler le jeton (R8).
func TestRegistrationHidesToken(t *testing.T) {
	registration := Registration{ID: 7, UUID: "uuid-a", Token: runnerToken}

	var output bytes.Buffer
	slog.New(slog.NewJSONHandler(&output, nil)).Info("essai", "runner", registration, "jeton", registration.Token)
	slog.New(slog.NewTextHandler(&output, nil)).Info("essai", "runner", registration, "jeton", registration.Token)
	fmt.Fprintf(&output, "%v %+v %#v %s %q", registration, registration, registration, registration.Token, registration.Token)

	if strings.Contains(output.String(), runnerToken) {
		t.Errorf("le jeton apparaît : %s", output.String())
	}
	if !strings.Contains(output.String(), "uuid-a") {
		t.Errorf("le reste de l'inscription devrait rester lisible : %s", output.String())
	}
}

func TestDeleteRunner(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		wantError bool
	}{
		{name: "supprimé", status: http.StatusNoContent},
		{name: "déjà disparu : le but est atteint", status: http.StatusNotFound},
		{name: "accès refusé", status: http.StatusForbidden, wantError: true},
		{name: "panne de Forgejo", status: http.StatusInternalServerError, wantError: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodDelete {
					t.Errorf("méthode %s, attendu DELETE", r.Method)
				}
				if want := "/api/v1/orgs/mon-organisation/actions/runners/7"; r.URL.Path != want {
					t.Errorf("chemin %s, attendu %s", r.URL.Path, want)
				}
				w.WriteHeader(test.status)
			})
			err := client.DeleteRunner(context.Background(), 7)
			if (err != nil) != test.wantError {
				t.Errorf("erreur obtenue : %v, erreur attendue : %t", err, test.wantError)
			}
		})
	}
}

func TestDeleteRunnerForgejoDown(t *testing.T) {
	client := New("http://127.0.0.1:0", "mon-organisation", testToken, http.DefaultTransport)
	if err := client.DeleteRunner(context.Background(), 7); err == nil {
		t.Error("aucune erreur alors que Forgejo est injoignable")
	}
}
