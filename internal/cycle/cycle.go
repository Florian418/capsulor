// Package cycle fait tourner Capsulor : observer Forgejo et Proxmox, décider, agir.
package cycle

import (
	"context"

	"capsulor/internal/decision"
	"capsulor/internal/proxmox"
)

// Forge est ce dont la boucle a besoin de Forgejo.
type Forge interface {
	Attempts(ctx context.Context) ([]decision.Attempt, error)
	Runners(ctx context.Context) ([]decision.Runner, error)
}

// Hypervisor est ce dont la boucle a besoin de Proxmox.
type Hypervisor interface {
	State(ctx context.Context, vmid int) (proxmox.State, error)
}

// Capsule désigne une VM jetable et son instantané propre.
type Capsule struct {
	Name     string
	VMID     int
	Snapshot string
}

// Cycle relie Forgejo, Proxmox et la décision.
type Cycle struct {
	forge      Forge
	hypervisor Hypervisor
	capsules   []Capsule
}

// New prépare la boucle pour ces capsules.
func New(forge Forge, hypervisor Hypervisor, capsules []Capsule) *Cycle {
	return &Cycle{forge: forge, hypervisor: hypervisor, capsules: capsules}
}
