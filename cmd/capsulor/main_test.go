package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Florian418/capsulor/internal/config"
	"github.com/Florian418/capsulor/internal/cycle"
	"github.com/Florian418/capsulor/internal/decision"
)

// platform simule Forgejo et Proxmox derrière un même serveur HTTPS, et note les actions reçues.
type platform struct {
	*httptest.Server
	mutex   sync.Mutex
	actions []string
	jobs    string
	rights  string // réponse sur les droits du jeton Proxmox
	refuse  string // début des chemins refusés
	created context.CancelFunc
}

func newPlatform(t *testing.T) *platform {
	p := &platform{jobs: "null", rights: `{"data": {"/vms/134": {"VM.Audit": 1, "VM.PowerMgmt": 1, "VM.Snapshot.Rollback": 1, "VM.GuestAgent.FileWrite": 1}}}`}
	p.Server = httptest.NewTLSServer(p)
	t.Cleanup(p.Close)
	return p
}

func (p *platform) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	wantToken := "token jeton-forgejo"
	if strings.HasPrefix(r.URL.Path, "/api2/") {
		wantToken = "PVEAPIToken=jeton-proxmox"
	}
	if r.Header.Get("Authorization") != wantToken || p.refuse != "" && strings.HasPrefix(r.URL.Path, p.refuse) {
		w.WriteHeader(http.StatusForbidden)
		return
	}

	const runners = "/api/v1/orgs/mon-organisation/actions/runners"
	const node = "/api2/json/nodes/mon-noeud"
	if r.Method != http.MethodGet {
		p.actions = append(p.actions, r.Method+" "+r.URL.Path)
	}
	switch r.Method + " " + r.URL.Path {
	case "GET " + runners + "/jobs":
		io.WriteString(w, p.jobs)
	case "GET " + runners:
		w.Header().Set("X-Total-Count", "0")
		io.WriteString(w, "[]")
	case "POST " + runners:
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"id": 7, "uuid": "uuid-a", "token": "jeton-runner"}`)
		p.created()
	case "GET " + node + "/qemu/134/status/current":
		io.WriteString(w, `{"data": {"status": "stopped", "uptime": 0}}`)
	case "GET /api2/json/access/permissions":
		io.WriteString(w, p.rights)
	case "GET " + node + "/tasks/UPID/status":
		io.WriteString(w, `{"data": {"status": "stopped", "exitstatus": "OK"}}`)
	default:
		io.WriteString(w, `{"data": "UPID"}`)
	}
}

// files écrit la configuration, les jetons et l'autorité du faux serveur, et rend le chemin de la première.
func files(t *testing.T, p *platform) string {
	t.Helper()
	dir := t.TempDir()
	path := func(name string) string { return filepath.ToSlash(filepath.Join(dir, name)) }
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: p.Certificate().Raw})
	content := fmt.Sprintf(`{
		"forgejo": {"url": %q, "organization": "mon-organisation", "token_file": %q, "ca_file": %q},
		"proxmox": {"url": %q, "node": "mon-noeud", "token_file": %q, "ca_file": %q},
		"labels": ["docker"],
		"capsules": [{"name": "capsule-1", "vmid": 134, "snapshot": "propre"}]
	}`, p.URL, path("forgejo"), path("ca"), p.URL, path("proxmox"), path("ca"))
	for name, data := range map[string]string{
		"config": content, "forgejo": "jeton-forgejo\n", "proxmox": "jeton-proxmox\n", "ca": string(ca),
	} {
		if err := os.WriteFile(path(name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path("config")
}

func edit(t *testing.T, path, old, new string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.ReplaceAll(string(content), old, new)
	if changed == string(content) {
		t.Fatalf("%q absent de %s", old, path)
	}
	if err := os.WriteFile(path, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRunLaunchesWaitingJob(t *testing.T) {
	p := newPlatform(t)
	p.jobs = `[{"id": 1, "handle": "handle-a", "runs_on": ["docker"], "status": "waiting"}]`
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	p.created = cancel // demander l'arrêt dès que la capsule est lancée

	var output bytes.Buffer
	if code := run(ctx, []string{"-config", files(t, p)}, &output); code != 0 {
		t.Errorf("code de sortie %d, attendu 0 :\n%s", code, output.String())
	}

	want := []string{
		"POST /api2/json/nodes/mon-noeud/qemu/134/snapshot/propre/rollback",
		"POST /api2/json/nodes/mon-noeud/qemu/134/status/start",
		"POST /api/v1/orgs/mon-organisation/actions/runners",
	}
	if !slices.Equal(p.actions, want) {
		t.Errorf("obtenu %q, attendu %q", p.actions, want)
	}
	for line := range strings.Lines(output.String()) {
		if !json.Valid([]byte(line)) {
			t.Errorf("ligne de journal qui n'est pas du JSON : %s", line)
		}
	}
	for _, message := range []string{"Capsulor démarre", "capsule lancée", "Capsulor s'arrête"} {
		if !strings.Contains(output.String(), message) {
			t.Errorf("%q manque dans les journaux :\n%s", message, output.String())
		}
	}
	if strings.Contains(output.String(), "jeton-") {
		t.Errorf("un jeton apparaît dans les journaux :\n%s", output.String())
	}
}

func TestRunRefusesToStart(t *testing.T) {
	tests := []struct {
		name   string
		change func(t *testing.T, p *platform, path string)
		want   string
	}{
		{
			name:   "configuration invalide",
			change: func(t *testing.T, _ *platform, path string) { edit(t, path, "mon-noeud", "") },
			want:   "proxmox.node",
		},
		{
			name:   "certificat du serveur signé par une autorité inconnue",
			change: func(t *testing.T, _ *platform, path string) { removeCA(t, path) },
			want:   "certificate",
		},
		{
			name: "autorité illisible",
			change: func(t *testing.T, _ *platform, path string) {
				edit(t, filepath.Join(filepath.Dir(path), "ca"), "CERTIFICATE", "AUTRE")
			},
			want: "aucun certificat",
		},
		{
			name:   "fichier d'autorité absent",
			change: func(t *testing.T, _ *platform, path string) { os.Remove(filepath.Join(filepath.Dir(path), "ca")) },
			want:   "ca",
		},
		{
			name:   "jeton Forgejo absent",
			change: func(t *testing.T, _ *platform, path string) { os.Remove(filepath.Join(filepath.Dir(path), "forgejo")) },
			want:   "forgejo",
		},
		{
			name:   "jeton Proxmox absent",
			change: func(t *testing.T, _ *platform, path string) { os.Remove(filepath.Join(filepath.Dir(path), "proxmox")) },
			want:   "proxmox",
		},
		{
			name:   "jeton refusé par Forgejo",
			change: func(_ *testing.T, p *platform, _ string) { p.refuse = "/api/v1/" },
			want:   "403",
		},
		{
			name:   "droit manquant dans Proxmox",
			change: func(_ *testing.T, p *platform, _ string) { p.rights = `{"data": {"/vms/134": {"VM.Audit": 1}}}` },
			want:   "VM.PowerMgmt",
		},
		{
			name:   "jeton refusé par Proxmox",
			change: func(_ *testing.T, p *platform, _ string) { p.refuse = "/api2/" },
			want:   "403",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			p := newPlatform(t)
			p.jobs = `[{"id": 1, "handle": "handle-a", "runs_on": ["docker"], "status": "waiting"}]`
			path := files(t, p)
			test.change(t, p, path)

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var output bytes.Buffer
			if code := run(ctx, []string{"-config", path}, &output); code != 1 {
				t.Errorf("code de sortie %d, attendu 1", code)
			}
			if !strings.Contains(output.String(), test.want) {
				t.Errorf("%q manque dans l'explication : %s", test.want, output.String())
			}
			if len(p.actions) != 0 {
				t.Errorf("actions faites malgré le refus : %q", p.actions)
			}
			if strings.Contains(output.String(), "jeton-") {
				t.Errorf("un jeton apparaît : %s", output.String())
			}
		})
	}
}

// removeCA retire les deux « ca_file » : seules les autorités du système restent.
func removeCA(t *testing.T, path string) {
	t.Helper()
	ca := filepath.ToSlash(filepath.Join(filepath.Dir(path), "ca"))
	edit(t, path, ca, "")
}

func TestRunRefusesUnknownOption(t *testing.T) {
	if code := run(context.Background(), []string{"-inconnue"}, io.Discard); code != 2 {
		t.Errorf("code de sortie %d, attendu 2", code)
	}
}

func TestSettings(t *testing.T) {
	limits, capsules := settings(config.Config{
		Labels:   []string{"docker", "arm"},
		Capsules: []config.Capsule{{Name: "capsule-1", VMID: 134, Snapshot: "propre"}, {Name: "capsule-2", VMID: 135, Snapshot: "neuf"}},
		Delays:   config.Delays{Interval: 1, MaxStartup: 2, MaxWait: 3, MaxJobDuration: 4, MaxShutdown: 5},
	})
	if want := (decision.Config{Labels: []string{"docker", "arm"}, MaxStartup: 2, MaxWait: 3, MaxJobDuration: 4, MaxShutdown: 5}); !reflect.DeepEqual(limits, want) {
		t.Errorf("obtenu %+v, attendu %+v", limits, want)
	}
	if want := []cycle.Capsule{{Name: "capsule-1", VMID: 134, Snapshot: "propre"}, {Name: "capsule-2", VMID: 135, Snapshot: "neuf"}}; !slices.Equal(capsules, want) {
		t.Errorf("obtenu %+v, attendu %+v", capsules, want)
	}
}
