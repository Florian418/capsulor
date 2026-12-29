package cycle

import (
	"context"
	"fmt"
	"slices"

	"github.com/Florian418/capsulor/internal/decision"
)

// Fichiers attendus par la VM. La présence de readyFile déclenche le job : il est écrit en dernier.
const (
	tokenFile = "/run/capsulor/token"
	jobFile   = "/run/capsulor/job.env"
	readyFile = "/run/capsulor/pret"
)

// act exécute la décision. Une action ratée est notée au journal, puis réexaminée au passage suivant.
func (c *Cycle) act(ctx context.Context, observation decision.Observation, choice decision.Decision) {
	for _, name := range choice.Conflicts {
		c.logger.Warn("un autre runner porte nos labels : aucun lancement", "runner", name)
	}
	for _, stop := range choice.Stops {
		c.stop(ctx, stop)
	}
	for _, id := range choice.OrphanRunners {
		c.deleteRunner(ctx, id)
	}
	for _, capsule := range observation.Capsules {
		isStopping := slices.ContainsFunc(choice.Stops, func(stop decision.Stop) bool {
			return stop.Capsule == capsule.Name
		})
		if capsule.PoweredOn && !isStopping && c.memory.awaitsDeposit(capsule.Name) {
			c.deposit(ctx, c.find(capsule.Name))
		}
	}
	for _, launch := range choice.Launches {
		c.launch(ctx, c.find(launch.Capsule), launch.Handle)
	}
}

// stop éteint une capsule. Son runner, s'il existe encore, est supprimé au passage suivant comme tout
// runner oublié.
func (c *Cycle) stop(ctx context.Context, stop decision.Stop) {
	logger := c.logger.With("capsule", stop.Capsule, "handle", c.memory.handle(stop.Capsule), "reason", stop.Reason)
	if err := c.hypervisor.Stop(ctx, c.find(stop.Capsule).VMID); err != nil {
		logger.Error("arrêt de la capsule raté", "error", err)
		return
	}
	logger.Warn("capsule arrêtée")
}

func (c *Cycle) deleteRunner(ctx context.Context, id int64) {
	if err := c.forge.DeleteRunner(ctx, id); err != nil {
		c.logger.Error("suppression d'un runner oublié ratée", "runner_id", id, "error", err)
		return
	}
	c.logger.Info("runner oublié supprimé", "runner_id", id)
}

// launch remet une capsule à neuf, l'allume et crée son runner. Le jeton est déposé à un passage suivant,
// quand le système de la VM a démarré. Après un échec, la capsule restée allumée n'a pas d'occupant connu :
// elle sera arrêtée.
func (c *Cycle) launch(ctx context.Context, capsule Capsule, handle string) {
	logger := c.logger.With("capsule", capsule.Name, "handle", handle)
	fail := func(step string, err error) {
		c.memory.capsuleFailed(capsule.Name, c.now())
		logger.Error("lancement raté", "step", step, "error", err)
	}

	if err := c.hypervisor.Rollback(ctx, capsule.VMID, capsule.Snapshot); err != nil {
		fail("retour à l'état propre", err)
		return
	}
	if err := c.hypervisor.Start(ctx, capsule.VMID); err != nil {
		fail("allumage", err)
		return
	}
	registration, err := c.forge.CreateRunner(ctx, decision.RunnerPrefix(capsule.Name)+handle)
	if err != nil {
		fail("création du runner", err)
		return
	}
	c.memory.launched(capsule.Name, handle, registration)
	logger.Info("capsule lancée")
}

// deposit confie le jeton et le job à une capsule allumée. Tant que son agent ne répond pas, l'essai
// recommence au passage suivant.
func (c *Cycle) deposit(ctx context.Context, capsule Capsule) {
	handle := c.memory.handle(capsule.Name)
	registration := c.memory.registration(capsule.Name)
	logger := c.logger.With("capsule", capsule.Name, "handle", handle)

	job := fmt.Sprintf("CAPSULOR_UUID=%s\nCAPSULOR_HANDLE=%s\n", registration.UUID, handle)
	if err := c.hypervisor.WriteFile(ctx, capsule.VMID, tokenFile, string(registration.Token)); err != nil {
		logger.Info("la capsule n'est pas encore prête", "error", err)
		return
	}
	if err := c.hypervisor.WriteFile(ctx, capsule.VMID, jobFile, job); err != nil {
		logger.Info("la capsule n'est pas encore prête", "error", err)
		return
	}
	// Le job part dès que ce fichier existe : une erreur ne prouve pas qu'il n'est pas parti.
	if err := c.hypervisor.WriteFile(ctx, capsule.VMID, readyFile, "1"); err != nil {
		logger.Warn("job peut-être déjà parti", "error", err)
	}
	c.memory.deposited(capsule.Name, c.now())
	logger.Info("job confié à la capsule")
}

// find retrouve une capsule de la configuration. La décision ne nomme que celles-là.
func (c *Cycle) find(name string) Capsule {
	i := slices.IndexFunc(c.capsules, func(capsule Capsule) bool { return capsule.Name == name })
	return c.capsules[i]
}
