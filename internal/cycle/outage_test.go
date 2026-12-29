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

// outage puts a Forgejo or Proxmox outage between Capsulor and the simulated world. A job already handed
// over continues: the outage only affects what Capsulor sees.
type outage struct {
	*world
	forgejoDown bool
	proxmoxDown bool
	actions     int // attempted changes during the outage
}

var errDown = errors.New("does not answer")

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

// A one-hour outage, starting at different moments, with jobs of 10 seconds or 30 minutes: almost no action
// during it, no job cut off, and everything back to normal afterwards.
func TestSurvivesHourLongOutage(t *testing.T) {
	const hour = 360 // cycles
	const long = 180
	tests := []struct {
		name       string
		forgejo    bool
		proxmox    bool
		maxActions int
	}{
		// A capsule already launched can still receive its three files, after a try that came too early.
		{name: "Forgejo", forgejo: true, maxActions: 4},
		{name: "Proxmox", proxmox: true, maxActions: 0},
		{name: "both", forgejo: true, proxmox: true, maxActions: 0},
	}
	for _, test := range tests {
		for i := range 20 {
			begin, jobPasses := i/2, 1
			if i%2 == 1 {
				jobPasses = long
			}
			t.Run(fmt.Sprintf("%s, from cycle %d, jobs of %d cycles", test.name, begin+1, jobPasses), func(t *testing.T) {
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
					t.Errorf("%d actions during the outage, want at most %d", o.actions, test.maxActions)
				}
				o.check()
			})
		}
	}
}
