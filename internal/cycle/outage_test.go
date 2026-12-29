package cycle

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Florian418/capsulor/internal/decision"
	"github.com/Florian418/capsulor/internal/forgejo"
	"github.com/Florian418/capsulor/internal/proxmox"
)

// outage place entre Capsulor et le monde simulé une panne de Forgejo ou de Proxmox. Le job déjà confié
// continue : la panne ne touche que ce que Capsulor voit.
type outage struct {
	*world
	forgejoDown bool
	proxmoxDown bool
	actions     int // tentatives de modification pendant la panne
}

var errDown = errors.New("ne répond pas")

func (o *outage) action(down bool) error {
	if o.forgejoDown || o.proxmoxDown {
		o.actions++
	}
	if down {
		return errDown
	}
	return nil
}

func (o *outage) Attempts(ctx context.Context) ([]decision.Attempt, error) {
	if o.forgejoDown {
		return nil, errDown
	}
	return o.world.Attempts(ctx)
}

func (o *outage) Runners(ctx context.Context) ([]decision.Runner, error) {
	if o.forgejoDown {
		return nil, errDown
	}
	return o.world.Runners(ctx)
}

func (o *outage) CreateRunner(ctx context.Context, name string) (forgejo.Registration, error) {
	if err := o.action(o.forgejoDown); err != nil {
		return forgejo.Registration{}, err
	}
	return o.world.CreateRunner(ctx, name)
}

func (o *outage) DeleteRunner(ctx context.Context, id int64) error {
	if err := o.action(o.forgejoDown); err != nil {
		return err
	}
	return o.world.DeleteRunner(ctx, id)
}

func (o *outage) State(ctx context.Context, vmid int) (proxmox.State, error) {
	if o.proxmoxDown {
		return proxmox.State{}, errDown
	}
	return o.world.State(ctx, vmid)
}

func (o *outage) Rollback(ctx context.Context, vmid int, snapshot string) error {
	if err := o.action(o.proxmoxDown); err != nil {
		return err
	}
	return o.world.Rollback(ctx, vmid, snapshot)
}

func (o *outage) Start(ctx context.Context, vmid int) error {
	if err := o.action(o.proxmoxDown); err != nil {
		return err
	}
	return o.world.Start(ctx, vmid)
}

func (o *outage) Stop(ctx context.Context, vmid int) error {
	if err := o.action(o.proxmoxDown); err != nil {
		return err
	}
	return o.world.Stop(ctx, vmid)
}

func (o *outage) WriteFile(ctx context.Context, vmid int, path, content string) error {
	if err := o.action(o.proxmoxDown); err != nil {
		return err
	}
	return o.world.WriteFile(ctx, vmid, path, content)
}

// Une heure de panne, commencée à différents moments, avec des jobs de 10 secondes ou de 30 minutes : presque
// aucune action pendant, aucun job coupé, et tout rentre dans l'ordre après.
func TestSurvivesHourLongOutage(t *testing.T) {
	const hour = 360 // passages
	const long = 180
	tests := []struct {
		name       string
		forgejo    bool
		proxmox    bool
		maxActions int
	}{
		// Une capsule déjà lancée peut encore recevoir ses trois fichiers, après un essai trop tôt.
		{name: "Forgejo", forgejo: true, maxActions: 4},
		{name: "Proxmox", proxmox: true, maxActions: 0},
		{name: "les deux", forgejo: true, proxmox: true, maxActions: 0},
	}
	for _, test := range tests {
		for i := range 20 {
			begin, jobPasses := i/2, 1
			if i%2 == 1 {
				jobPasses = long
			}
			t.Run(fmt.Sprintf("%s, dès le passage %d, jobs de %d passages", test.name, begin+1, jobPasses), func(t *testing.T) {
				o := &outage{world: newWorld(t, capsule1)}
				o.jobPasses = jobPasses
				cycle := newTestCycle(o, o, []Capsule{capsule1})
				cycle.now = func() time.Time { return o.clock }
				for pass := range begin + hour + 2*long + 60 {
					isDown := pass >= begin && pass < begin+hour
					o.forgejoDown, o.proxmoxDown = isDown && test.forgejo, isDown && test.proxmox
					cycle.RunOnce(context.Background())
					o.tick()
				}
				if o.actions > test.maxActions {
					t.Errorf("%d actions pendant la panne, au plus %d attendues", o.actions, test.maxActions)
				}
				o.check()
			})
		}
	}
}
