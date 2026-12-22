package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const valid = `{
	"forgejo": {"url": "https://forge.example", "organization": "mon-organisation", "token_file": "/secrets/forgejo", "ca_file": "/ca/forge.pem"},
	"proxmox": {"url": "https://pve.example:8006", "node": "mon-noeud", "token_file": "/secrets/proxmox"},
	"labels": ["docker"],
	"capsules": [{"name": "capsule-1", "vmid": 134, "snapshot": "propre"}]
}`

// write range un texte dans un fichier temporaire et rend son chemin.
func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fichier")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad(t *testing.T) {
	got, err := Load(write(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Forgejo:  Forgejo{URL: "https://forge.example", Organization: "mon-organisation", TokenFile: "/secrets/forgejo", CAFile: "/ca/forge.pem"},
		Proxmox:  Proxmox{URL: "https://pve.example:8006", Node: "mon-noeud", TokenFile: "/secrets/proxmox"},
		Labels:   []string{"docker"},
		Capsules: []Capsule{{Name: "capsule-1", VMID: 134, Snapshot: "propre"}},
		Delays: Delays{
			Interval:       Duration(10 * time.Second),
			MaxStartup:     Duration(3 * time.Minute),
			MaxWait:        Duration(10 * time.Minute),
			MaxJobDuration: Duration(2 * time.Hour),
			MaxShutdown:    Duration(2 * time.Minute),
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("obtenu %+v, attendu %+v", got, want)
	}
}

func TestLoadChangesOneDelay(t *testing.T) {
	got, err := Load(write(t, strings.Replace(valid, `"labels"`, `"delays": {"max_job_duration": "45m"}, "labels"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if got.Delays.MaxJobDuration != Duration(45*time.Minute) || got.Delays.MaxWait != Duration(10*time.Minute) {
		t.Errorf("obtenu %+v : seule la durée d'un job devrait changer", got.Delays)
	}
}

func TestLoadRefuses(t *testing.T) {
	tests := []struct {
		name string
		old  string // morceau de la configuration valide à remplacer
		new  string
		want string // mot attendu dans l'erreur
	}{
		{name: "JSON illisible", old: `"labels"`, new: `labels`, want: "invalid"},
		{name: "faute de frappe dans un champ", old: `"labels"`, new: `"lables"`, want: "lables"},
		{name: "texte après la configuration", old: "\n}", new: "\n} {}", want: "après"},
		{name: "Forgejo sans TLS", old: "https://forge", new: "http://forge", want: "forgejo.url"},
		{name: "Proxmox sans TLS", old: "https://pve", new: "http://pve", want: "proxmox.url"},
		{name: "adresse sans machine", old: "https://forge.example", new: "https://", want: "forgejo.url"},
		{name: "adresse illisible", old: "https://forge.example", new: "https://forge example", want: "forgejo.url"},
		{name: "adresse avec un chemin", old: "https://forge.example", new: "https://forge.example/api", want: "forgejo.url"},
		{name: "organisation absente", old: "mon-organisation", new: "", want: "forgejo.organization"},
		{name: "jeton Forgejo absent", old: "/secrets/forgejo", new: "", want: "forgejo.token_file"},
		{name: "nœud absent", old: "mon-noeud", new: "", want: "proxmox.node"},
		{name: "jeton Proxmox absent", old: "/secrets/proxmox", new: "", want: "proxmox.token_file"},
		{name: "aucun label", old: `["docker"]`, new: `[]`, want: "labels"},
		{name: "label vide", old: `["docker"]`, new: `["docker", ""]`, want: "labels"},
		{name: "aucune capsule", old: `[{"name": "capsule-1", "vmid": 134, "snapshot": "propre"}]`, new: `[]`, want: "capsules"},
		{name: "nom de capsule vide", old: `"capsule-1"`, new: `""`, want: "nom"},
		{name: "nom de capsule avec une espace", old: `"capsule-1"`, new: `"capsule 1"`, want: "nom"},
		{name: "vmid absent", old: `"vmid": 134, `, new: ``, want: "vmid"},
		{name: "instantané absent", old: `"propre"`, new: `""`, want: "snapshot"},
		{name: "deux capsules du même nom", old: `"propre"}`, new: `"propre"}, {"name": "capsule-1", "vmid": 135, "snapshot": "propre"}`, want: "deux fois"},
		{name: "deux capsules sur la même VM", old: `"propre"}`, new: `"propre"}, {"name": "capsule-2", "vmid": 134, "snapshot": "propre"}`, want: "deux fois"},
		{name: "durée sans unité", old: `"labels"`, new: `"delays": {"interval": "10"}, "labels"`, want: "10"},
		{name: "intervalle nul", old: `"labels"`, new: `"delays": {"interval": "0s"}, "labels"`, want: "delays.interval"},
		{name: "démarrage nul", old: `"labels"`, new: `"delays": {"max_startup": "0s"}, "labels"`, want: "delays.max_startup"},
		{name: "attente nulle", old: `"labels"`, new: `"delays": {"max_wait": "0s"}, "labels"`, want: "delays.max_wait"},
		{name: "durée de job négative", old: `"labels"`, new: `"delays": {"max_job_duration": "-1h"}, "labels"`, want: "delays.max_job_duration"},
		{name: "extinction nulle", old: `"labels"`, new: `"delays": {"max_shutdown": "0s"}, "labels"`, want: "delays.max_shutdown"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			content := strings.Replace(valid, test.old, test.new, 1)
			if content == valid {
				t.Fatal("le test ne change rien à la configuration")
			}
			_, err := Load(write(t, content))
			if err == nil {
				t.Fatal("configuration acceptée")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("l'erreur devrait citer %q : %v", test.want, err)
			}
		})
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	content := strings.NewReplacer("mon-organisation", "", "mon-noeud", "").Replace(valid)
	_, err := Load(write(t, content))
	if err == nil || !strings.Contains(err.Error(), "forgejo.organization") || !strings.Contains(err.Error(), "proxmox.node") {
		t.Errorf("les deux problèmes devraient être signalés d'un coup : %v", err)
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Error("aucune erreur pour un fichier absent")
	}
}

func TestReadToken(t *testing.T) {
	got, err := ReadToken(write(t, "jeton-de-test\n"))
	if err != nil || got != "jeton-de-test" {
		t.Errorf("obtenu %q, %v : le retour à la ligne final devrait être retiré", got, err)
	}
}

func TestReadTokenRefuses(t *testing.T) {
	for name, content := range map[string]string{
		"fichier vide":     "\n",
		"plusieurs mots":   "Authorization: token jeton-de-test",
		"plusieurs lignes": "jeton-de-test\nautre",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ReadToken(write(t, content))
			if err == nil {
				t.Fatal("jeton accepté")
			}
			if strings.Contains(err.Error(), "jeton-de-test") {
				t.Errorf("le jeton apparaît dans l'erreur : %v", err)
			}
		})
	}
	if _, err := ReadToken(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Error("aucune erreur pour un fichier absent")
	}
}
