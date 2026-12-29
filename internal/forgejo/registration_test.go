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

const runnerToken = "secret-of-runner"

func TestCreateRunner(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method %s, want POST", r.Method)
		}
		if want := "/api/v1/orgs/my-organization/actions/runners"; r.URL.Path != want {
			t.Errorf("path %s, want %s", r.URL.Path, want)
		}
		if got := r.Header.Get("Authorization"); got != "token "+testToken {
			t.Errorf("Authorization header %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("unreadable body: %v", err)
		}
		if body["name"] != "capsulor-capsule-1-handle-a" || body["ephemeral"] != true {
			t.Errorf("body %v: wrong name or ephemeral", body)
		}
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"id": 7, "uuid": "uuid-a", "token": "`+runnerToken+`"}`)
	})

	got, err := client.CreateRunner(context.Background(), "capsulor-capsule-1-handle-a")
	if err != nil {
		t.Fatal(err)
	}
	if want := (Registration{ID: 7, UUID: "uuid-a", Token: runnerToken}); got != want {
		t.Errorf("registration differs from the expected one: id %d, uuid %q", got.ID, got.UUID)
	}
}

func TestCreateRunnerErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "access denied", status: http.StatusForbidden, body: `{"id": 7, "uuid": "uuid-a", "token": "secret-of-runner"}`},
		{name: "response truncated after the token", status: http.StatusCreated, body: `{"id": 7, "uuid": "uuid-a", "token": "secret-of-runner"`},
		{name: "missing id", status: http.StatusCreated, body: `{"uuid": "uuid-a", "token": "secret-of-runner"}`},
		{name: "missing uuid", status: http.StatusCreated, body: `{"id": 7, "token": "secret-of-runner"}`},
		{name: "missing token", status: http.StatusCreated, body: `{"id": 7, "uuid": "uuid-a"}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				io.WriteString(w, test.body)
			})
			_, err := client.CreateRunner(context.Background(), "nom")
			if err == nil {
				t.Fatal("no error")
			}
			if strings.Contains(err.Error(), runnerToken) || strings.Contains(err.Error(), testToken) {
				t.Errorf("a token appears in the error: %v", err)
			}
		})
	}
}

// Logging the registration by mistake must not reveal the token (R8).
func TestRegistrationHidesToken(t *testing.T) {
	registration := Registration{ID: 7, UUID: "uuid-a", Token: runnerToken}

	var output bytes.Buffer
	slog.New(slog.NewJSONHandler(&output, nil)).Info("trial", "runner", registration, "token", registration.Token)
	slog.New(slog.NewTextHandler(&output, nil)).Info("trial", "runner", registration, "token", registration.Token)
	fmt.Fprintf(&output, "%v %+v %#v %s %q", registration, registration, registration, registration.Token, registration.Token)

	if strings.Contains(output.String(), runnerToken) {
		t.Errorf("the token appears: %s", output.String())
	}
	if !strings.Contains(output.String(), "uuid-a") {
		t.Errorf("the rest of the registration should stay readable: %s", output.String())
	}
}

func TestDeleteRunner(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		wantError bool
	}{
		{name: "deleted", status: http.StatusNoContent},
		{name: "already gone: the goal is reached", status: http.StatusNotFound},
		{name: "access denied", status: http.StatusForbidden, wantError: true},
		{name: "Forgejo failure", status: http.StatusInternalServerError, wantError: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodDelete {
					t.Errorf("method %s, want DELETE", r.Method)
				}
				if want := "/api/v1/orgs/my-organization/actions/runners/7"; r.URL.Path != want {
					t.Errorf("path %s, want %s", r.URL.Path, want)
				}
				w.WriteHeader(test.status)
			})
			err := client.DeleteRunner(context.Background(), 7)
			if (err != nil) != test.wantError {
				t.Errorf("got error: %v, want an error: %t", err, test.wantError)
			}
		})
	}
}

func TestDeleteRunnerForgejoDown(t *testing.T) {
	client := New("http://127.0.0.1:0", "my-organization", testToken, http.DefaultTransport)
	if err := client.DeleteRunner(context.Background(), 7); err == nil {
		t.Error("no error although Forgejo is unreachable")
	}
}
