// Capsulor donne à chaque job de Forgejo Actions une VM Proxmox remise à neuf, puis l'éteint.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Florian418/capsulor/internal/config"
	"github.com/Florian418/capsulor/internal/cycle"
	"github.com/Florian418/capsulor/internal/decision"
	"github.com/Florian418/capsulor/internal/forgejo"
	"github.com/Florian418/capsulor/internal/proxmox"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout))
}

// run démarre Capsulor et rend son code de sortie. Les journaux vont dans output, une ligne JSON chacun.
func run(ctx context.Context, arguments []string, output io.Writer) int {
	flags := flag.NewFlagSet("capsulor", flag.ContinueOnError)
	flags.SetOutput(output)
	path := flags.String("config", "/etc/capsulor/config.json", "fichier de configuration")
	if err := flags.Parse(arguments); err != nil {
		return 2
	}
	logger := slog.New(slog.NewJSONHandler(output, nil))

	loaded, err := config.Load(*path)
	if err != nil {
		logger.Error("démarrage impossible", "error", err)
		return 1
	}
	loop, err := connect(loaded, logger)
	if err != nil {
		logger.Error("démarrage impossible", "error", err)
		return 1
	}
	if err := loop.Check(ctx); err != nil {
		logger.Error("démarrage impossible : Forgejo ou Proxmox ne répond pas comme prévu", "error", err)
		return 1
	}

	logger.Info("Capsulor démarre", "organization", loaded.Forgejo.Organization, "labels", loaded.Labels, "capsules", len(loaded.Capsules))
	loop.Run(ctx, time.Duration(loaded.Delays.Interval))
	logger.Info("Capsulor s'arrête")
	return 0
}

// connect relie la boucle aux vrais Forgejo et Proxmox.
func connect(loaded config.Config, logger *slog.Logger) (*cycle.Cycle, error) {
	forgejoToken, err := config.ReadToken(loaded.Forgejo.TokenFile)
	if err != nil {
		return nil, fmt.Errorf("jeton de Forgejo : %w", err)
	}
	proxmoxToken, err := config.ReadToken(loaded.Proxmox.TokenFile)
	if err != nil {
		return nil, fmt.Errorf("jeton de Proxmox : %w", err)
	}
	forgejoTransport, err := newTransport(loaded.Forgejo.CAFile)
	if err != nil {
		return nil, fmt.Errorf("autorité de Forgejo : %w", err)
	}
	proxmoxTransport, err := newTransport(loaded.Proxmox.CAFile)
	if err != nil {
		return nil, fmt.Errorf("autorité de Proxmox : %w", err)
	}

	forge := forgejo.New(loaded.Forgejo.URL, loaded.Forgejo.Organization, forgejoToken, forgejoTransport)
	hypervisor := proxmox.New(loaded.Proxmox.URL, loaded.Proxmox.Node, proxmoxToken, proxmoxTransport)
	limits, capsules := settings(loaded)
	return cycle.New(forge, hypervisor, limits, capsules, logger), nil
}

// settings traduit la configuration pour la décision et la boucle.
func settings(loaded config.Config) (decision.Config, []cycle.Capsule) {
	var capsules []cycle.Capsule
	for _, capsule := range loaded.Capsules {
		capsules = append(capsules, cycle.Capsule(capsule))
	}
	return decision.Config{
		Labels:         loaded.Labels,
		MaxStartup:     time.Duration(loaded.Delays.MaxStartup),
		MaxWait:        time.Duration(loaded.Delays.MaxWait),
		MaxJobDuration: time.Duration(loaded.Delays.MaxJobDuration),
		MaxShutdown:    time.Duration(loaded.Delays.MaxShutdown),
	}, capsules
}

// newTransport vérifie les certificats avec cette seule autorité, ou celles du système si caFile est vide.
func newTransport(caFile string) (*http.Transport, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile == "" {
		return transport, nil
	}
	content, err := os.ReadFile(caFile)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(content) {
		return nil, fmt.Errorf("aucun certificat dans %s", caFile)
	}
	transport.TLSClientConfig.RootCAs = pool
	return transport, nil
}
