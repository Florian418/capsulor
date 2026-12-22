package proxmox

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const testUPID = "UPID:mon-noeud:0001:0002:0003:qmstart:134:capsulor@pve!test:"

// newTaskClient relie un client à un faux Proxmox : une action rend testUPID, puis chaque lecture de la
// tâche donne la réponse suivante de statuses, la dernière étant répétée.
func newTaskClient(t *testing.T, wantPath string, statuses ...string) *Client {
	t.Helper()
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == wantPath:
			io.WriteString(w, `{"data": "`+testUPID+`"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api2/json/nodes/mon-noeud/tasks/"+testUPID+"/status":
			io.WriteString(w, statuses[0])
			if len(statuses) > 1 {
				statuses = statuses[1:]
			}
		default:
			t.Errorf("appel inattendu : %s %s", r.Method, r.URL.Path)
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
			name:   "revenir à l'état propre",
			path:   "/api2/json/nodes/mon-noeud/qemu/134/snapshot/propre/rollback",
			action: func(c *Client) error { return c.Rollback(context.Background(), 134, "propre") },
		},
		{
			name:   "allumer",
			path:   "/api2/json/nodes/mon-noeud/qemu/134/status/start",
			action: func(c *Client) error { return c.Start(context.Background(), 134) },
		},
		{
			name:   "éteindre tout de suite (R9)",
			path:   "/api2/json/nodes/mon-noeud/qemu/134/status/stop",
			action: func(c *Client) error { return c.Stop(context.Background(), 134) },
		},
	}

	for _, test := range tests {
		t.Run(test.name+" : attendre la fin de la tâche", func(t *testing.T) {
			client := newTaskClient(t, test.path,
				`{"data": {"status": "running"}}`,
				`{"data": {"status": "running"}}`,
				`{"data": {"status": "stopped", "exitstatus": "OK"}}`,
			)
			if err := test.action(client); err != nil {
				t.Error(err)
			}
		})
		t.Run(test.name+" : la tâche échoue (P1)", func(t *testing.T) {
			client := newTaskClient(t, test.path, `{"data": {"status": "stopped", "exitstatus": "disque plein"}}`)
			err := test.action(client)
			if err == nil {
				t.Fatal("aucune erreur")
			}
			if !strings.Contains(err.Error(), "disque plein") {
				t.Errorf("la raison de Proxmox manque dans l'erreur : %v", err)
			}
		})
	}
}

// Une tâche au résultat inconnu ne vaut jamais un succès : la VM ne serait peut-être pas propre (R1).
func TestTaskErrors(t *testing.T) {
	tests := []struct {
		name   string
		status string
	}{
		{name: "tâche finie sans résultat", status: `{"data": {"status": "stopped"}}`},
		{name: "réponse sans données", status: `{"data": null}`},
		{name: "réponse illisible", status: `<html></html>`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTaskClient(t, "/api2/json/nodes/mon-noeud/qemu/134/status/start", test.status)
			client.taskTimeout = 200 * time.Millisecond
			if err := client.Start(context.Background(), 134); err == nil {
				t.Error("aucune erreur")
			}
		})
	}
}

func TestTaskNeverEnds(t *testing.T) {
	client := newTaskClient(t, "/api2/json/nodes/mon-noeud/qemu/134/status/start", `{"data": {"status": "running"}}`)
	client.taskTimeout = 50 * time.Millisecond

	done := make(chan error, 1)
	go func() { done <- client.Start(context.Background(), 134) }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("aucune erreur pour une tâche sans fin")
		}
	case <-time.After(3 * time.Second):
		t.Error("l'attente ne s'arrête pas")
	}
}

func TestActionRefused(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "accès refusé", status: http.StatusForbidden, body: `{"data": "` + testUPID + `"}`},
		{name: "numéro de tâche absent", status: http.StatusOK, body: `{"data": null}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					t.Errorf("appel inattendu : %s %s", r.Method, r.URL.Path)
				}
				w.WriteHeader(test.status)
				io.WriteString(w, test.body)
			})
			if err := client.Start(context.Background(), 134); err == nil {
				t.Error("aucune erreur")
			}
		})
	}
}
