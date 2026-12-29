# Capsulor

[![CI](https://github.com/Florian418/capsulor/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Florian418/capsulor/actions/workflows/ci.yml)

Capsulor gives every Forgejo Actions job its own freshly reset Proxmox VM, then powers it off.

A CI job runs code you do not fully control: dependencies, build scripts, third-party actions. On a permanent runner, whatever a job leaves behind is still there for the next one. With Capsulor, each job starts from the same clean snapshot, with a runner registration that is valid for that job only.

**Status:** v1, in service on one home lab since December 2026. I am its only known user so far.

## How it works

```mermaid
sequenceDiagram
  participant C as Capsulor
  participant F as Forgejo
  participant P as Proxmox
  participant V as Capsule (VM)
  C->>F: Any waiting jobs?
  F-->>C: One attempt (handle)
  C->>P: Roll back to the clean snapshot
  C->>P: Start the VM
  C->>F: Create an ephemeral runner
  F-->>C: uuid, token
  C->>P: Drop token and handle into the VM (QEMU agent)
  V->>F: Run that attempt only
  V->>V: Power off
  C->>F: Remove the runner if it is still registered
```

A *capsule* is a VM prepared in advance and powered off between jobs. Capsulor does not create or destroy VMs.

On my hardware, a job starts 16 seconds after the rollback begins, plus up to 10 seconds of polling (measured on 2026-12-22).

## Design choices

- **No rollback, no job.** A capsule is started only if its rollback has just succeeded.
- **No database.** Capsulor reads the real state from Forgejo and Proxmox on every cycle, so it can be killed at any step and recover.
- **No connection to the VM.** Files are dropped through the QEMU agent. Capsulor reads nothing the VM produces, except whether it is powered on.
- **No listening port.** It polls; there are no webhooks and no web interface.
- **No answer never means "no jobs".** If Forgejo or Proxmox is down, nothing new is started.
- **Go standard library only.**

The rules, the failure cases and the rejected options are in [docs/SPEC.md](docs/SPEC.md) (also [in French](docs/SPEC.fr.md)).

## Requirements

- Forgejo 15.0 or later, and an organization whose jobs Capsulor will handle
- Forgejo Runner 12.8 or later, inside the VMs
- One Proxmox VE node
- Go 1.26.2 or later, only to build it yourself

Tested with Forgejo 15.0, Forgejo Runner 13.3.0 and Proxmox VE 9.3.1.

## Setup

### 1. Get the binary

Download `capsulor-linux-amd64` and `SHA256SUMS` from the [latest release](https://github.com/Florian418/capsulor/releases/latest), then check the file:

```sh
sha256sum -c SHA256SUMS
```

Releases after v1.0.0 also carry a signed provenance, which shows the commit and the workflow that built the binary:

```sh
gh attestation verify capsulor-linux-amd64 --repo Florian418/capsulor
```

Or build it yourself:

```sh
go build -o capsulor ./cmd/capsulor
```

### 2. Proxmox token

Create an API token with privilege separation. Grant these privileges on the capsule VMs only:

| Privilege | Used to |
|---|---|
| `VM.Audit` | Read the VM state |
| `VM.PowerMgmt` | Start and stop the VM |
| `VM.Snapshot.Rollback` | Return to the clean snapshot |
| `VM.GuestAgent.FileWrite` | Drop the job files |

Token file content: `user@realm!tokenid=secret`.

### 3. Forgejo token

Create a dedicated account that owns the organization and nothing else, with a `write:organization` token. Read [Limits](#limits) first: this token is broader than Capsulor needs.

Capsulor's labels must be its own. If another runner of the organization has one of them, Capsulor reports it and stops taking jobs.

### 4. The VM

Capsulor writes three files to `/run/capsulor/`, in this order:

| File | Content |
|---|---|
| `token` | The runner token |
| `job.env` | `CAPSULOR_UUID` and `CAPSULOR_HANDLE` |
| `ready` | Ignored. Its presence means the other two are complete |

The VM needs the QEMU agent, a `/run/capsulor/` directory reserved for root, and two systemd units. This is a shortened version of my own units; add your own hardening.

`capsulor-job.path` (enabled):

```ini
[Path]
PathExists=/run/capsulor/ready

[Install]
WantedBy=multi-user.target
```

`capsulor-job.service`:

```ini
[Unit]
Wants=network-online.target
After=network-online.target
SuccessAction=poweroff
FailureAction=poweroff

[Service]
Type=exec
User=runner
EnvironmentFile=/run/capsulor/job.env
LoadCredential=token:/run/capsulor/token
# "ready" stays in place: without this, the end of the job would trigger another one.
ExecStartPre=+/usr/bin/systemctl --no-block stop capsulor-job.path
ExecStart=/usr/local/bin/forgejo-runner one-job -c /etc/forgejo-runner/config.yml --url https://forgejo.example.org --uuid ${CAPSULOR_UUID} --handle ${CAPSULOR_HANDLE} --token-url file:%d/token --label <your-label> --wait
```

Power the VM off, then take the snapshot. It must contain no permanent runner token and no runner daemon.

### 5. Configuration

`/etc/capsulor/config.json` by default, or `-config <path>`:

```json
{
  "forgejo": {
    "url": "https://forgejo.example.org",
    "organization": "my-org",
    "token_file": "/etc/capsulor/forgejo-token",
    "ca_file": "/etc/capsulor/ca.pem"
  },
  "proxmox": {
    "url": "https://proxmox.example.org:8006",
    "node": "pve",
    "token_file": "/etc/capsulor/proxmox-token",
    "ca_file": "/etc/capsulor/ca.pem"
  },
  "labels": ["capsule"],
  "capsules": [
    { "name": "runner-1", "vmid": 201, "snapshot": "clean" },
    { "name": "runner-2", "vmid": 202, "snapshot": "clean" }
  ],
  "delays": {
    "interval": "10s",
    "max_startup": "3m",
    "max_wait": "10m",
    "max_job_duration": "2h",
    "max_shutdown": "2m"
  }
}
```

`ca_file` and `delays` are optional; the delays above are the defaults. HTTPS is required and certificates are always verified. An invalid configuration prevents startup.

Run a **single instance** of Capsulor. Stop it before working on a capsule: it powers off any capsule that has no job.

## Limits

- **The Forgejo token is too powerful.** Forgejo has no permission limited to runners ([open request](https://codeberg.org/forgejo/design/issues/80)). A stolen token can delete the organization's repositories. Keep backups.
- **`VM.GuestAgent.FileWrite` can write any file in the VM.** Grant it on capsules only.
- **Capsulor does not filter the network.** What a job can reach is up to your firewall.
- One Forgejo organization and one Proxmox node per instance.
- The host's memory is not checked before starting a capsule.
- No Prometheus metrics yet. Logs are JSON lines on standard output.

## Tests

```sh
go test ./...
```

The tests simulate Forgejo, Proxmox and the clock. They kill Capsulor at every step, alone and combined with each failure listed in the specification, and check that no job ever starts on a VM that was not reset.

Also tried on real VMs: a killed Capsulor, a restart during a job, Forgejo stopped for five minutes, and two jobs at once on two VMs.

## Alternatives

[kuiper-forge](https://github.com/AstroHQ/kuiper-forge) is broader: it supports GitHub and Forgejo, Proxmox and macOS VMs, and webhooks, with a coordinator and agents. Capsulor covers one case, Forgejo with one Proxmox node, in a single program.

## Development

I built Capsulor, assisted by Claude Code, and I run it for my own CI. AI-written tests can pass without proving much, so I check those of the decision logic with mutation testing ([Gremlins](https://github.com/go-gremlins/gremlins)).

[mise](https://mise.jdx.dev) installs the tools and runs the same tasks on a workstation and in CI:

```sh
mise trust
mise run hook   # once per clone: scan for secrets and test before each push
mise run test
```

Versions are computed from the commit messages ([Conventional Commits](https://www.conventionalcommits.org)): `fix:` gives a patch, `feat:` a minor and `feat!:` a major version. A push to `main` that calls for one publishes a release, once the tests, the mutation tests and [govulncheck](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck) pass. govulncheck also runs every week.

## License

[MIT](LICENSE). Capsulor is provided as is, without any warranty. You are responsible for your own infrastructure: read the code and try it on test VMs first.
