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
	"forgejo": {"url": "https://forge.example", "organization": "my-organization", "token_file": "/secrets/forgejo", "ca_file": "/ca/forge.pem"},
	"proxmox": {"url": "https://pve.example:8006", "node": "my-node", "token_file": "/secrets/proxmox"},
	"labels": ["docker"],
	"capsules": [{"name": "capsule-1", "vmid": 134, "snapshot": "clean"}]
}`

// write puts a text in a temporary file and returns its path.
func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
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
		Forgejo:  Forgejo{URL: "https://forge.example", Organization: "my-organization", TokenFile: "/secrets/forgejo", CAFile: "/ca/forge.pem"},
		Proxmox:  Proxmox{URL: "https://pve.example:8006", Node: "my-node", TokenFile: "/secrets/proxmox"},
		Labels:   []string{"docker"},
		Capsules: []Capsule{{Name: "capsule-1", VMID: 134, Snapshot: "clean"}},
		Delays: Delays{
			Interval:       Duration(10 * time.Second),
			MaxStartup:     Duration(3 * time.Minute),
			MaxWait:        Duration(10 * time.Minute),
			MaxJobDuration: Duration(2 * time.Hour),
			MaxShutdown:    Duration(2 * time.Minute),
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestLoadChangesOneDelay(t *testing.T) {
	got, err := Load(write(t, strings.Replace(valid, `"labels"`, `"delays": {"max_job_duration": "45m"}, "labels"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if got.Delays.MaxJobDuration != Duration(45*time.Minute) || got.Delays.MaxWait != Duration(10*time.Minute) {
		t.Errorf("got %+v: only the job duration should change", got.Delays)
	}
}

func TestLoadRefuses(t *testing.T) {
	tests := []struct {
		name string
		old  string // part of the valid configuration to replace
		new  string
		want string // word expected in the error
	}{
		{name: "unreadable JSON", old: `"labels"`, new: `labels`, want: "invalid"},
		{name: "typo in a field", old: `"labels"`, new: `"lables"`, want: "lables"},
		{name: "text after the configuration", old: "\n}", new: "\n} {}", want: "after"},
		{name: "Forgejo without TLS", old: "https://forge", new: "http://forge", want: "forgejo.url"},
		{name: "Proxmox without TLS", old: "https://pve", new: "http://pve", want: "proxmox.url"},
		{name: "address without a host", old: "https://forge.example", new: "https://", want: "forgejo.url"},
		{name: "unreadable address", old: "https://forge.example", new: "https://forge example", want: "forgejo.url"},
		{name: "address with a path", old: "https://forge.example", new: "https://forge.example/api", want: "forgejo.url"},
		{name: "missing organization", old: "my-organization", new: "", want: "forgejo.organization"},
		{name: "missing Forgejo token", old: "/secrets/forgejo", new: "", want: "forgejo.token_file"},
		{name: "missing node", old: "my-node", new: "", want: "proxmox.node"},
		{name: "missing Proxmox token", old: "/secrets/proxmox", new: "", want: "proxmox.token_file"},
		{name: "no label", old: `["docker"]`, new: `[]`, want: "labels"},
		{name: "empty label", old: `["docker"]`, new: `["docker", ""]`, want: "labels"},
		{name: "no capsule", old: `[{"name": "capsule-1", "vmid": 134, "snapshot": "clean"}]`, new: `[]`, want: "capsules"},
		{name: "empty capsule name", old: `"capsule-1"`, new: `""`, want: "rejected"},
		{name: "capsule name with a space", old: `"capsule-1"`, new: `"capsule 1"`, want: "rejected"},
		{name: "missing vmid", old: `"vmid": 134, `, new: ``, want: "vmid"},
		{name: "missing snapshot", old: `"clean"`, new: `""`, want: "snapshot"},
		{name: "two capsules with the same name", old: `"clean"}`, new: `"clean"}, {"name": "capsule-1", "vmid": 135, "snapshot": "clean"}`, want: "twice"},
		{name: "two capsules on the same VM", old: `"clean"}`, new: `"clean"}, {"name": "capsule-2", "vmid": 134, "snapshot": "clean"}`, want: "twice"},
		{name: "duration without a unit", old: `"labels"`, new: `"delays": {"interval": "10"}, "labels"`, want: "10"},
		{name: "zero interval", old: `"labels"`, new: `"delays": {"interval": "0s"}, "labels"`, want: "delays.interval"},
		{name: "zero startup", old: `"labels"`, new: `"delays": {"max_startup": "0s"}, "labels"`, want: "delays.max_startup"},
		{name: "zero wait", old: `"labels"`, new: `"delays": {"max_wait": "0s"}, "labels"`, want: "delays.max_wait"},
		{name: "negative job duration", old: `"labels"`, new: `"delays": {"max_job_duration": "-1h"}, "labels"`, want: "delays.max_job_duration"},
		{name: "zero shutdown", old: `"labels"`, new: `"delays": {"max_shutdown": "0s"}, "labels"`, want: "delays.max_shutdown"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			content := strings.Replace(valid, test.old, test.new, 1)
			if content == valid {
				t.Fatal("the test changes nothing in the configuration")
			}
			_, err := Load(write(t, content))
			if err == nil {
				t.Fatal("configuration accepted")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("the error should mention %q: %v", test.want, err)
			}
		})
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	content := strings.NewReplacer("my-organization", "", "my-node", "").Replace(valid)
	_, err := Load(write(t, content))
	if err == nil || !strings.Contains(err.Error(), "forgejo.organization") || !strings.Contains(err.Error(), "proxmox.node") {
		t.Errorf("both problems should be reported at once: %v", err)
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Error("no error for a missing file")
	}
}

func TestReadToken(t *testing.T) {
	got, err := ReadToken(write(t, "secret-for-tests\n"))
	if err != nil || got != "secret-for-tests" {
		t.Errorf("got %q, %v: the trailing newline should be removed", got, err)
	}
}

func TestReadTokenRefuses(t *testing.T) {
	for name, content := range map[string]string{
		"empty file":    "\n",
		"several words": "Authorization: token secret-for-tests",
		"several lines": "secret-for-tests\nother",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ReadToken(write(t, content))
			if err == nil {
				t.Fatal("token accepted")
			}
			if strings.Contains(err.Error(), "secret-for-tests") {
				t.Errorf("the token appears in the error: %v", err)
			}
		})
	}
	if _, err := ReadToken(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Error("no error for a missing file")
	}
}
