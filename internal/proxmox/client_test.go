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

const testToken = "capsulor@pve!test=secret-for-tests"

// newTestClient connects a client to a fake Proxmox that answers with handler.
func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return New(server.URL, "my-node", testToken, http.DefaultTransport)
}

func TestStateRequest(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method %s, want GET", r.Method)
		}
		if want := "/api2/json/nodes/my-node/qemu/134/status/current"; r.URL.Path != want {
			t.Errorf("path %s, want %s", r.URL.Path, want)
		}
		if got := r.Header.Get("Authorization"); got != "PVEAPIToken="+testToken {
			t.Errorf("Authorization header %q", got)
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
			name: "VM off",
			body: `{"data": {"vmid": 134, "name": "runner", "status": "stopped", "uptime": 0}}`,
			want: State{},
		},
		{
			name: "VM on for 90 seconds",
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
				t.Errorf("got %+v, want %+v", got, test.want)
			}
		})
	}
}

// A doubtful answer must give an error: "off" by default would make the capsule look free (R7).
func TestStateErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "access denied", status: http.StatusForbidden, body: `{"data": {"status": "stopped", "uptime": 0}}`},
		{name: "VM does not exist", status: http.StatusInternalServerError, body: `{"data": null}`},
		{name: "response without data", status: http.StatusOK, body: `{"data": null}`},
		{name: "truncated response", status: http.StatusOK, body: `{"data": {"status": "stopped", "uptime": 0}`},
		{name: "unknown state", status: http.StatusOK, body: `{"data": {"status": "other", "uptime": 0}}`},
		{name: "VM on, missing uptime", status: http.StatusOK, body: `{"data": {"status": "running"}}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				io.WriteString(w, test.body)
			})
			got, err := client.State(context.Background(), 134)
			if err == nil {
				t.Fatalf("no error, got %+v", got)
			}
			if strings.Contains(err.Error(), "secret-for-tests") {
				t.Errorf("the token appears in the error: %v", err)
			}
		})
	}
}

func TestStateRefusesRedirect(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			t.Error("redirect followed: the token went to another address")
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})
	if _, err := client.State(context.Background(), 134); err == nil {
		t.Error("no error for a redirect")
	}
}

func TestStateProxmoxDown(t *testing.T) {
	client := New("http://127.0.0.1:0", "my-node", testToken, http.DefaultTransport)
	if _, err := client.State(context.Background(), 134); err == nil {
		t.Error("no error although Proxmox is unreachable")
	}
}
