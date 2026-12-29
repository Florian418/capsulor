package proxmox

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const testUPID = "UPID:my-node:0001:0002:0003:qmstart:134:capsulor@pve!test:"

// newTaskClient connects a client to a fake Proxmox: an action returns testUPID, then each read of the
// task gives the next answer from statuses, the last one being repeated.
func newTaskClient(t *testing.T, wantPath string, statuses ...string) *Client {
	t.Helper()
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == wantPath:
			io.WriteString(w, `{"data": "`+testUPID+`"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api2/json/nodes/my-node/tasks/"+testUPID+"/status":
			io.WriteString(w, statuses[0])
			if len(statuses) > 1 {
				statuses = statuses[1:]
			}
		default:
			t.Errorf("unexpected call: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	client.pollInterval = time.Millisecond
	client.taskTimeout = 5 * time.Second
	return client
}

func TestActions(t *testing.T) {
	tests := []struct {
		name   string
		path   string
		action func(*Client) error
	}{
		{
			name:   "return to the clean state",
			path:   "/api2/json/nodes/my-node/qemu/134/snapshot/clean/rollback",
			action: func(c *Client) error { return c.Rollback(context.Background(), 134, "clean") },
		},
		{
			name:   "allumer",
			path:   "/api2/json/nodes/my-node/qemu/134/status/start",
			action: func(c *Client) error { return c.Start(context.Background(), 134) },
		},
		{
			name:   "power off at once (R9)",
			path:   "/api2/json/nodes/my-node/qemu/134/status/stop",
			action: func(c *Client) error { return c.Stop(context.Background(), 134) },
		},
	}

	for _, test := range tests {
		t.Run(test.name+": wait for the end of the task", func(t *testing.T) {
			client := newTaskClient(t, test.path,
				`{"data": {"status": "running"}}`,
				`{"data": {"status": "running"}}`,
				`{"data": {"status": "stopped", "exitstatus": "OK"}}`,
			)
			if err := test.action(client); err != nil {
				t.Error(err)
			}
		})
		t.Run(test.name+": the task fails (P1)", func(t *testing.T) {
			client := newTaskClient(t, test.path, `{"data": {"status": "stopped", "exitstatus": "disk full"}}`)
			err := test.action(client)
			if err == nil {
				t.Fatal("no error")
			}
			if !strings.Contains(err.Error(), "disk full") {
				t.Errorf("Proxmox's reason is missing from the error: %v", err)
			}
		})
	}
}

// A task with an unknown result is never a success: the VM might not be clean (R1).
func TestTaskErrors(t *testing.T) {
	tests := []struct {
		name   string
		status string
	}{
		{name: "task finished without a result", status: `{"data": {"status": "stopped"}}`},
		{name: "response without data", status: `{"data": null}`},
		{name: "unreadable response", status: `<html></html>`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTaskClient(t, "/api2/json/nodes/my-node/qemu/134/status/start", test.status)
			client.taskTimeout = 200 * time.Millisecond
			if err := client.Start(context.Background(), 134); err == nil {
				t.Error("no error")
			}
		})
	}
}

func TestTaskNeverEnds(t *testing.T) {
	client := newTaskClient(t, "/api2/json/nodes/my-node/qemu/134/status/start", `{"data": {"status": "running"}}`)
	client.taskTimeout = 50 * time.Millisecond

	done := make(chan error, 1)
	go func() { done <- client.Start(context.Background(), 134) }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("no error for an endless task")
		}
	case <-time.After(3 * time.Second):
		t.Error("the wait does not stop")
	}
}

func TestActionRefused(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "access denied", status: http.StatusForbidden, body: `{"data": "` + testUPID + `"}`},
		{name: "missing task ID", status: http.StatusOK, body: `{"data": null}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					t.Errorf("unexpected call: %s %s", r.Method, r.URL.Path)
				}
				w.WriteHeader(test.status)
				io.WriteString(w, test.body)
			})
			if err := client.Start(context.Background(), 134); err == nil {
				t.Error("no error")
			}
		})
	}
}
