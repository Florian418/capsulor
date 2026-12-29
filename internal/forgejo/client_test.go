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

const testToken = "secret-for-tests"

// newTestClient connects a client to a fake Forgejo that answers with handler.
func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return New(server.URL, "my-organization", testToken, http.DefaultTransport)
}

func TestAttemptsRequest(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method %s, want GET", r.Method)
		}
		if want := "/api/v1/orgs/my-organization/actions/runners/jobs"; r.URL.Path != want {
			t.Errorf("path %s, want %s", r.URL.Path, want)
		}
		if got := r.Header.Get("Authorization"); got != "token "+testToken {
			t.Errorf("Authorization header %q", got)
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
			name: "no job: Forgejo answers null",
			body: `null`,
		},
		{
			name: "one waiting job and one running job",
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
				t.Errorf("got %+v, want %+v", got, test.want)
			}
		})
	}
}

// A doubtful answer must give an error: an empty list would mean "no job" (R7).
func TestAttemptsErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "access denied", status: http.StatusForbidden, body: `null`},
		{name: "Forgejo failure", status: http.StatusInternalServerError, body: `[]`},
		{name: "HTML page instead of JSON", status: http.StatusOK, body: `<html></html>`},
		{name: "empty response", status: http.StatusOK, body: ``},
		{name: "truncated response", status: http.StatusOK, body: `[{"id": 12, "handle": "handle-b"`},
		{name: "job without a handle", status: http.StatusOK, body: `[{"id": 12, "status": "waiting"}]`},
		{name: "job without an id", status: http.StatusOK, body: `[{"handle": "handle-b", "status": "waiting"}]`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				io.WriteString(w, test.body)
			})
			got, err := client.Attempts(context.Background())
			if err == nil {
				t.Fatalf("no error, got %+v", got)
			}
			if strings.Contains(err.Error(), testToken) {
				t.Errorf("the token appears in the error: %v", err)
			}
		})
	}
}

func TestAttemptsForgejoDown(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	client := New(server.URL, "my-organization", testToken, http.DefaultTransport)
	if _, err := client.Attempts(context.Background()); err == nil {
		t.Error("no error although Forgejo is down")
	}
}

func TestAttemptsHidesInvalidToken(t *testing.T) {
	client := New("http://127.0.0.1", "my-organization", testToken+"\n", http.DefaultTransport)
	_, err := client.Attempts(context.Background())
	if err == nil {
		t.Fatal("no error for a token containing a newline")
	}
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("the token appears in the error: %v", err)
	}
}

func TestAttemptsRefusesRedirect(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			t.Error("redirect followed: the token went to another address")
			io.WriteString(w, "null")
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})
	if _, err := client.Attempts(context.Background()); err == nil {
		t.Error("no error for a redirect")
	}
}
