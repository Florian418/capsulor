// Package config reads and validates Capsulor's configuration.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Config is the content of the configuration file. Tokens live in separate files.
type Config struct {
	Forgejo  Forgejo   `json:"forgejo"`
	Proxmox  Proxmox   `json:"proxmox"`
	Labels   []string  `json:"labels"`
	Capsules []Capsule `json:"capsules"`
	Delays   Delays    `json:"delays"`
}

// Forgejo tells where to find the instance. CAFile is optional: without it, the system CAs apply.
type Forgejo struct {
	URL          string `json:"url"`
	Organization string `json:"organization"`
	TokenFile    string `json:"token_file"`
	CAFile       string `json:"ca_file"`
}

// Proxmox tells where to find the node. CAFile is optional: without it, the system CAs apply.
type Proxmox struct {
	URL       string `json:"url"`
	Node      string `json:"node"`
	TokenFile string `json:"token_file"`
	CAFile    string `json:"ca_file"`
}

// Capsule is a disposable VM.
type Capsule struct {
	Name     string `json:"name"`
	VMID     int    `json:"vmid"`
	Snapshot string `json:"snapshot"`
}

// Delays groups the durations. Each has a default value.
type Delays struct {
	Interval       Duration `json:"interval"`
	MaxStartup     Duration `json:"max_startup"`
	MaxWait        Duration `json:"max_wait"`
	MaxJobDuration Duration `json:"max_job_duration"`
	MaxShutdown    Duration `json:"max_shutdown"`
}

// Duration is written "10s", "3m" or "2h" in the file.
type Duration time.Duration

// UnmarshalText reads a duration with its unit.
func (d *Duration) UnmarshalText(text []byte) error {
	parsed, err := time.ParseDuration(string(text))
	*d = Duration(parsed)
	return err
}

// Load reads the file and rejects any doubtful configuration, reporting every problem at once.
func Load(path string) (Config, error) {
	file, err := os.Open(path)
	if err != nil {
		return Config{}, err
	}
	defer file.Close()

	config := Config{Delays: Delays{
		Interval:       Duration(10 * time.Second),
		MaxStartup:     Duration(3 * time.Minute),
		MaxWait:        Duration(10 * time.Minute),
		MaxJobDuration: Duration(2 * time.Hour),
		MaxShutdown:    Duration(2 * time.Minute),
	}}
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields() // a typo would silently leave a default value
	if err := decoder.Decode(&config); err != nil {
		return Config{}, fmt.Errorf("reading %s: %w", path, err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return Config{}, fmt.Errorf("reading %s: extra text after the configuration", path)
	}
	if err := config.validate(); err != nil {
		return Config{}, fmt.Errorf("invalid configuration %s:\n%w", path, err)
	}
	return config, nil
}

func (c Config) validate() error {
	problems := []error{
		validateURL("forgejo.url", c.Forgejo.URL),
		required("forgejo.organization", c.Forgejo.Organization),
		required("forgejo.token_file", c.Forgejo.TokenFile),
		validateURL("proxmox.url", c.Proxmox.URL),
		required("proxmox.node", c.Proxmox.Node),
		required("proxmox.token_file", c.Proxmox.TokenFile),
		validateCapsules(c.Capsules),
		positive("delays.interval", c.Delays.Interval),
		positive("delays.max_startup", c.Delays.MaxStartup),
		positive("delays.max_wait", c.Delays.MaxWait),
		positive("delays.max_job_duration", c.Delays.MaxJobDuration),
		positive("delays.max_shutdown", c.Delays.MaxShutdown),
	}
	if len(c.Labels) == 0 || slices.Contains(c.Labels, "") {
		problems = append(problems, errors.New("labels: at least one label, none empty"))
	}
	return errors.Join(problems...)
}

// capsuleName restricts the characters: a capsule's name is part of its runners' names.
var capsuleName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

func validateCapsules(capsules []Capsule) error {
	if len(capsules) == 0 {
		return errors.New("capsules: at least one capsule")
	}
	var problems []error
	names := map[string]bool{}
	vmids := map[int]bool{}
	for _, capsule := range capsules {
		if !capsuleName.MatchString(capsule.Name) {
			problems = append(problems, fmt.Errorf("capsules: name %q rejected, only a-z, 0-9 and -", capsule.Name))
		}
		if capsule.VMID <= 0 {
			problems = append(problems, fmt.Errorf("capsules: missing or invalid vmid for %q", capsule.Name))
		}
		if names[capsule.Name] || vmids[capsule.VMID] {
			problems = append(problems, fmt.Errorf("capsules: %q or VM %d appears twice", capsule.Name, capsule.VMID))
		}
		problems = append(problems, required("capsules: snapshot of"+capsule.Name, capsule.Snapshot))
		names[capsule.Name] = true
		vmids[capsule.VMID] = true
	}
	return errors.Join(problems...)
}

// validateURL requires HTTPS and a bare address, such as https://host:port.
func validateURL(field, value string) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || value != "https://"+parsed.Host {
		return fmt.Errorf("%s: expected https://host or https://host:port", field)
	}
	return nil
}

func required(field, value string) error {
	if value == "" {
		return fmt.Errorf("%s: missing value", field)
	}
	return nil
}

func positive(field string, value Duration) error {
	if value <= 0 {
		return fmt.Errorf("%s: expected a duration greater than zero", field)
	}
	return nil
}

// ReadToken reads a single token from its file. Errors never quote its content.
func ReadToken(path string) (string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	words := strings.Fields(string(content))
	if len(words) != 1 {
		return "", fmt.Errorf("%s: expected a single token, without spaces", path)
	}
	return words[0], nil
}
