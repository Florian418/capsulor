// Package config lit et vérifie la configuration de Capsulor.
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

// Config est le contenu du fichier de configuration. Les jetons sont dans des fichiers séparés.
type Config struct {
	Forgejo  Forgejo   `json:"forgejo"`
	Proxmox  Proxmox   `json:"proxmox"`
	Labels   []string  `json:"labels"`
	Capsules []Capsule `json:"capsules"`
	Delays   Delays    `json:"delays"`
}

// Forgejo dit où trouver l'instance. CAFile est facultatif : sans lui, les autorités du système comptent.
type Forgejo struct {
	URL          string `json:"url"`
	Organization string `json:"organization"`
	TokenFile    string `json:"token_file"`
	CAFile       string `json:"ca_file"`
}

// Proxmox dit où trouver le nœud. CAFile est facultatif : sans lui, les autorités du système comptent.
type Proxmox struct {
	URL       string `json:"url"`
	Node      string `json:"node"`
	TokenFile string `json:"token_file"`
	CAFile    string `json:"ca_file"`
}

// Capsule est une VM jetable.
type Capsule struct {
	Name     string `json:"name"`
	VMID     int    `json:"vmid"`
	Snapshot string `json:"snapshot"`
}

// Delays regroupe les durées. Chacune a une valeur par défaut.
type Delays struct {
	Interval       Duration `json:"interval"`
	MaxStartup     Duration `json:"max_startup"`
	MaxWait        Duration `json:"max_wait"`
	MaxJobDuration Duration `json:"max_job_duration"`
	MaxShutdown    Duration `json:"max_shutdown"`
}

// Duration s'écrit « 10s », « 3m » ou « 2h » dans le fichier.
type Duration time.Duration

// UnmarshalText lit une durée avec son unité.
func (d *Duration) UnmarshalText(text []byte) error {
	parsed, err := time.ParseDuration(string(text))
	*d = Duration(parsed)
	return err
}

// Load lit le fichier et refuse toute configuration douteuse, en signalant tous les problèmes à la fois.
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
	decoder.DisallowUnknownFields() // une faute de frappe laisserait une valeur par défaut sans prévenir
	if err := decoder.Decode(&config); err != nil {
		return Config{}, fmt.Errorf("lecture de %s : %w", path, err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return Config{}, fmt.Errorf("lecture de %s : texte en trop après la configuration", path)
	}
	if err := config.validate(); err != nil {
		return Config{}, fmt.Errorf("configuration %s invalide :\n%w", path, err)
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
		problems = append(problems, errors.New("labels : au moins un label, et aucun vide"))
	}
	return errors.Join(problems...)
}

// capsuleName limite les caractères : le nom d'une capsule fait partie du nom de ses runners.
var capsuleName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

func validateCapsules(capsules []Capsule) error {
	if len(capsules) == 0 {
		return errors.New("capsules : au moins une capsule")
	}
	var problems []error
	names := map[string]bool{}
	vmids := map[int]bool{}
	for _, capsule := range capsules {
		if !capsuleName.MatchString(capsule.Name) {
			problems = append(problems, fmt.Errorf("capsules : nom %q refusé, seulement a-z, 0-9 et -", capsule.Name))
		}
		if capsule.VMID <= 0 {
			problems = append(problems, fmt.Errorf("capsules : vmid absent ou invalide pour %q", capsule.Name))
		}
		if names[capsule.Name] || vmids[capsule.VMID] {
			problems = append(problems, fmt.Errorf("capsules : %q ou la VM %d apparaît deux fois", capsule.Name, capsule.VMID))
		}
		problems = append(problems, required("capsules : snapshot de "+capsule.Name, capsule.Snapshot))
		names[capsule.Name] = true
		vmids[capsule.VMID] = true
	}
	return errors.Join(problems...)
}

// validateURL exige HTTPS et une adresse seule, comme https://machine:port.
func validateURL(field, value string) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || value != "https://"+parsed.Host {
		return fmt.Errorf("%s : attendu https://machine ou https://machine:port", field)
	}
	return nil
}

func required(field, value string) error {
	if value == "" {
		return fmt.Errorf("%s : valeur absente", field)
	}
	return nil
}

func positive(field string, value Duration) error {
	if value <= 0 {
		return fmt.Errorf("%s : durée supérieure à zéro attendue", field)
	}
	return nil
}

// ReadToken lit un jeton seul dans son fichier. Les erreurs ne citent jamais son contenu.
func ReadToken(path string) (string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	words := strings.Fields(string(content))
	if len(words) != 1 {
		return "", fmt.Errorf("%s : un jeton seul est attendu, sans espace", path)
	}
	return words[0], nil
}
