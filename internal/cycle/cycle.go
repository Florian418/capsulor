// Package cycle fait tourner Capsulor : observer Forgejo et Proxmox, décider, agir.
package cycle

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/Florian418/capsulor/internal/decision"
	"github.com/Florian418/capsulor/internal/forgejo"
	"github.com/Florian418/capsulor/internal/proxmox"
)

// Forge est ce dont la boucle a besoin de Forgejo.
type Forge interface {
	Attempts(ctx context.Context) ([]decision.Attempt, error)
	Runners(ctx context.Context) ([]decision.Runner, error)
	CreateRunner(ctx context.Context, name string) (forgejo.Registration, error)
	DeleteRunner(ctx context.Context, id int64) error
}

// Hypervisor est ce dont la boucle a besoin de Proxmox.
type Hypervisor interface {
	CheckPermissions(ctx context.Context, vmid int) error
	State(ctx context.Context, vmid int) (proxmox.State, error)
	Rollback(ctx context.Context, vmid int, snapshot string) error
	Start(ctx context.Context, vmid int) error
	Stop(ctx context.Context, vmid int) error
	WriteFile(ctx context.Context, vmid int, path, content string) error
}

// Capsule désigne une VM jetable et son instantané propre.
type Capsule struct {
	Name     string
	VMID     int
	Snapshot string
}

// Cycle relie Forgejo, Proxmox et la décision. Ses actions se suivent, sans rien faire en parallèle.
type Cycle struct {
	forge      Forge
	hypervisor Hypervisor
	config     decision.Config
	capsules   []Capsule
	logger     *slog.Logger
	memory     *memory
	now        func() time.Time

	silence     silence   // qui se tait depuis le dernier passage
	silentSince time.Time // début de la panne en cours
}

// New prépare la boucle pour ces capsules.
func New(forge Forge, hypervisor Hypervisor, config decision.Config, capsules []Capsule, logger *slog.Logger) *Cycle {
	return &Cycle{
		forge:      forge,
		hypervisor: hypervisor,
		config:     config,
		capsules:   capsules,
		logger:     logger,
		memory:     newMemory(),
		now:        time.Now,
	}
}

// Check vérifie, sans rien modifier, que Forgejo et Proxmox répondent, et que le jeton de Proxmox a tous
// ses droits. Forgejo ne permet pas ce second contrôle.
func (c *Cycle) Check(ctx context.Context) error {
	_, err := c.observe(ctx)
	problems := []error{err}
	for _, capsule := range c.capsules {
		problems = append(problems, c.hypervisor.CheckPermissions(ctx, capsule.VMID))
	}
	return errors.Join(problems...)
}

// Run enchaîne les passages jusqu'à l'annulation de ctx. Le passage en cours va au bout, pour ne pas
// abandonner un lancement à moitié fait ; les jobs en cours continuent sans Capsulor.
func (c *Cycle) Run(ctx context.Context, interval time.Duration) {
	for {
		c.RunOnce(context.WithoutCancel(ctx))
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// RunOnce fait un passage complet : observer, se souvenir, décider, agir.
func (c *Cycle) RunOnce(ctx context.Context) {
	observation, err := c.observe(ctx)
	c.logSilence(observation, err)
	for _, end := range c.memory.complete(&observation, c.now()) {
		c.logEnding(end)
	}
	c.act(ctx, observation, decision.Decide(c.config, observation))
}

// logEnding note la fin d'une occupation. Capsulor ignore si le job a réussi : Forgejo le sait.
func (c *Cycle) logEnding(end ending) {
	logger := c.logger.With("capsule", end.capsule, "handle", end.handle)
	switch end.status {
	case decision.Waiting:
		logger.Warn("capsule éteinte avant le début du job : il sera relancé")
	case decision.Running:
		logger.Warn("capsule éteinte, mais Forgejo voit encore le job en cours")
	default:
		logger.Info("job fini, capsule libre")
	}
}
