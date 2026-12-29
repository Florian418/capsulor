# Capsulor — specification

Version 0.10, 2026-12-29. Status: v1 in service. [Version française](SPEC.fr.md).

Capsulor gives every Forgejo Actions job a freshly reset Proxmox VM, then powers it off.

## 1. Vocabulary

| Word | In the code | Meaning |
|---|---|---|
| Capsule | `Capsule` | A Proxmox VM prepared in advance, powered off between two jobs |
| Clean state | `CleanState` | Cold snapshot (VM off, no memory) to which the capsule returns before each job |
| Attempt | `Attempt` | One execution of a job. Forgejo identifies it by a `handle`; rerunning a job creates a new attempt |
| Ephemeral runner | `Runner` | Forgejo registration valid for a single job, with its token |
| Launch | `Launch` | Complete sequence: return to the clean state, power-on, runner, deposit |
| Stop | `Stop`, `StopReason` | Forced power-off of a capsule, with its reason |
| Waiting queue | `waitingQueue` | Waiting attempts, from the oldest to the newest |
| Cycle | `Cycle` | One turn of the loop: read the real state, decide, act |

## 2. Scope

**Included**: one Forgejo instance (≥ 15.0), Forgejo Runner (≥ 12.8) in the capsules, one Proxmox VE node, a list of capsules, one job per capsule, **a single instance of Capsulor**.

**Excluded from v1**:

- creating, destroying and updating the VMs (OpenTofu and Ansible);
- running the jobs (`forgejo-runner`) and the queue (Forgejo);
- web interface, webhooks, other forges, other hypervisors;
- Prometheus metrics (`/metrics` page), planned after v1;
- checking the host's RAM (useful from two capsules up).

## 3. Use cases

| No. | As a | I want | So that |
|---|---|---|---|
| U1 | developer | to push code and see my job start by itself | I power nothing on by hand |
| U2 | administrator | every job to start from a fresh VM | a booby-trapped job cannot affect the next ones |
| U3 | administrator | every detected failure to bring the capsule back to the powered-off state, as soon as Proxmox and Forgejo answer | no VM or token stays active |
| U4 | administrator | to add a capsule in the configuration | more jobs run at the same time |
| U5 | administrator | to read every decision and its reason in the logs | I can understand what is stuck |

## 4. Normal sequence

```mermaid
sequenceDiagram
  participant C as Capsulor
  participant F as Forgejo
  participant P as Proxmox
  participant V as Capsule (VM)
  C->>F: Any waiting jobs?
  F-->>C: One attempt (handle)
  C->>P: Return to the clean state
  P-->>C: Task successful
  C->>P: Power on
  C->>F: Create an ephemeral runner
  F-->>C: uuid, token
  C->>P: Deposit token and handle in the VM
  P->>V: Written by the QEMU agent
  V->>F: one-job: run this attempt
  V->>V: Power off
  C->>P: Capsule off?
  C->>F: Runner still registered? Delete it
```

The runner is created only once the VM is powered on: a failed start leaves no token behind.

## 5. Rules

Each rule gives at least one test.

| No. | Rule |
|---|---|
| R1 | A capsule is powered on only if its return to the clean state **has just succeeded**, in the same sequence |
| R2 | A capsule receives at most one job between two returns to the clean state |
| R3 | An attempt is handed to only one capsule at a time |
| R4 | Only jobs whose labels are **all** in the configuration are taken; a job without a label is ignored |
| R5 | Capsulor acts only on the VMs in its configuration, and deletes a runner only if it is ephemeral, registered in its organization and named `capsulor-<configured capsule>-<handle>`; deletion is done by ID |
| R6 | A powered-on capsule without an identifiable occupant is stopped |
| R7 | If Forgejo or Proxmox does not answer, no new capsule is launched; the absence of an answer never means "no job". Without Forgejo, only the maximum duration (P4) stops a capsule; without Proxmox, no action |
| R8 | A token never appears in a log, an error message or a command line |
| R9 | When Capsulor stops a capsule, it does so at once, without waiting for the VM's system: its disk will be wiped anyway |
| R10 | Capsulor's labels are reserved for it: if another runner of the organization has one of them, Capsulor reports it and takes no more jobs. The check covers the runners of the whole instance; a runner registered on a single repository does not appear in that list |
| R11 | Attempts are served from the oldest to the newest (increasing `id`): Forgejo lists them in the opposite order |

## 6. States of a capsule

```mermaid
stateDiagram-v2
  [*] --> Free
  Free --> Preparing : waiting job
  Preparing --> Booting : clean state restored
  Booting --> Waiting : token deposited
  Waiting --> Busy : job started
  Busy --> Free : VM off
  Waiting --> Free : VM off
  Preparing --> Stopping : failure
  Booting --> Stopping : failure or delay
  Waiting --> Stopping : delay exceeded
  Busy --> Stopping : maximum duration
  Stopping --> Free : off, runner deleted
```

"Free" means powered off and available, not clean: the return to the clean state happens at the start of the next job (R1).

## 7. Failures

| No. | Failure | Response |
|---|---|---|
| P1 | The return to the clean state fails | Do not power on; try again after an increasing delay |
| P2 | The VM does not boot, or the agent does not answer | Stop after the startup delay |
| P3 | The job does not start (cancelled, or held back by a concurrency group) | Stop and delete the runner after the waiting delay, counted from the token deposit |
| P4 | The job exceeds the maximum duration | Stop and delete the runner. The duration is counted from the VM's power-on (`uptime`), so it is known even after a Capsulor restart. Forgejo marks the job as failed |
| P5 | The job is finished, the VM stays on | Stop after 2 minutes |
| P6 | Capsulor restarts while a capsule is on | Apply the recovery table (§ 8) |
| P7 | A `capsulor-…` runner no longer has a powered-on capsule | Delete it |
| P8 | The same attempt fails to start several times | Wait 1, 2, 4… minutes, 1 hour at most, between two tries |

Capsulor never reruns a job that has started: Forgejo marks it as failed and the user decides.

## 8. State after a restart

No database. On each cycle, Capsulor reads the real state again:

| Information | Source |
|---|---|
| Capsule powered on, and since when | Proxmox (`status`, `uptime`) |
| Occupant and attempt handed over | Runner name: `capsulor-<capsule>-<handle>` |
| Attempt waiting, running or finished | Forgejo's list of jobs |

Recovery, for a capsule found powered on when Capsulor starts:

| When it stopped | What Capsulor observes | Decision |
|---|---|---|
| Before the power-on | Capsule off | Nothing: it is free |
| After the power-on, before the runner was created | On, no runner | Stop it |
| After the runner was created, token deposited or not | On, runner present, attempt **waiting** for two cycles in a row | Stop it and delete the runner: no job has started, the attempt starts again on a fresh VM |
| During the job | On, attempt **running** | Keep watching |
| After the job | On, attempt finished | Stop it: at once if the runner is gone (R6), otherwise after the P5 delay |

Forgejo's list of jobs does not say which runner executes an attempt. R10 removes the doubt: a running attempt necessarily belongs to the capsule that carries its `handle`. The runner's displayed status (`active`, `idle`) is not used to decide: Forgejo 15 sets it to `idle` after 10 seconds without activity, even during a job.

Lost on restart: the increasing delays (P1, P8) and the count of the waiting delay (P3). Consequence: one extra try **on each** restart, with no risk for R1. The wait cannot be extended this way, since an attempt still waiting is given up on recovery. The systemd service spaces out its own restarts to avoid a loop.

## 9. Required access

### Proxmox

An API token with privilege separation, on the VMs of the configuration only:

| Privilege | Use |
|---|---|
| `VM.Audit` | Read the state |
| `VM.PowerMgmt` | Power on, power off |
| `VM.Snapshot.Rollback` | Return to the clean state, without being able to create or delete a snapshot |
| `VM.GuestAgent.FileWrite` | Deposit the token. Strong privilege: it writes any file of the VM with the agent's rights, with no path restriction. Its scope is therefore limited to the capsules |

### Forgejo

| Scope | Token needed in version 15 | Effect if the token is stolen |
|---|---|---|
| **Organization (chosen)** | Owner of the organization, `write:organization` | Manage the organization's secrets, teams and repositories, including deletion |
| Repository | Owner of the repository, `write:repository` | Change the code |

This token belongs to an **account dedicated to Capsulor**, with no other use, owner of the only organization whose jobs it handles. Forgejo has no permission limited to runners ([open request](https://codeberg.org/forgejo/design/issues/80)). At startup, Capsulor checks that both tokens are accepted and that the Proxmox one has its four privileges on each capsule; otherwise it stops with a clear message. The write permission of the Forgejo token cannot be checked without acting: its absence shows on the first launch.

## 10. Contract with the VM

Capsulor deposits three files in `/run/capsulor/` (in memory, erased at power-off):

1. `token`: the runner's token;
2. `job.env`: the `uuid` and the `handle`;
3. `ready`: content ignored, written **last**. Its presence triggers the job. An error on this deposit does not prove that the job has not started: what follows is judged on the state of the VM and of the attempt.

The VM, configured by Ansible, must:

- have the QEMU agent running and the `/run/capsulor/` directory reserved for root;
- watch for the **presence** of `ready` with a systemd unit, stop watching as soon as the job is launched, then run `forgejo-runner one-job --handle … --wait`;
- ignore a second trigger; Forgejo refuses a second job to an ephemeral runner anyway;
- power off when `one-job` ends, successful or not;
- contain neither a permanent token nor a `daemon` service in its clean state.

Capsulor reads nothing the VM produces: a compromised capsule can send it nothing, except whether it is on or off.

## 11. Configuration

One JSON file: addresses of Forgejo and Proxmox, TLS authority, organization, accepted labels, capsules (name, VMID, snapshot name), delays. Both tokens are read from separate files.

| Delay | Default value |
|---|---|
| Between two cycles | 10 s |
| VM startup | 3 min |
| Waiting for the job (P3), between the token deposit and the start of the job | 10 min |
| Maximum duration of a job (P4) | 2 h |
| VM power-off after its job (P5) | 2 min |

An invalid configuration prevents startup. TLS is always verified; no option disables it.

### Logs

One JSON line per event (`log/slog`) on standard output, collected by the systemd journal. An agent can send it to Loki; Capsulor depends on neither. Each decision gives its reason, with the capsule and the `handle` in separate fields. A Forgejo or Proxmox outage is reported when it starts, when the other one goes silent or comes back, then when it ends, with its duration; not on every cycle.

## 12. Architecture

| Package | Role | Tests |
|---|---|---|
| `internal/decision` | Receives the observed state and the time, returns the actions. No network call | Unit tests, one table row per rule and per failure |
| `internal/forgejo` | Forgejo API client | Fake HTTP server |
| `internal/proxmox` | Proxmox API client, waits for tasks | Fake HTTP server |
| `internal/cycle` | Loop: observe, decide, act | Forgejo and Proxmox simulated in memory, simulated clock |
| `cmd/capsulor` | Configuration, logs, clean shutdown | Startup with a valid and an invalid configuration |

Go standard library only in v1. Code, comments, tests, logs and commit messages are in English. This specification is the reference; a French translation is in `SPEC.fr.md`.

Mutation tests on `internal/decision` for each commit: an error introduced on purpose must make a test fail. An undetected error is fixed by adding a test, or justified if it does not change the result. Tool: [Gremlins](https://github.com/go-gremlins/gremlins).

## 13. Decisions

| Decision | Reason | Rejected |
|---|---|---|
| `ready` file deposited last | The agent creates a file, then writes it: a watched file can be read while empty. The content of `ready` does not matter | Watching `job.env` (`PathChanged`): triggered on creation, trial of 2026-12-22 |
| Token deposited by the QEMU agent | No connection from Capsulor to a VM that runs untrusted code, no SSH key to keep | SSH: network flow, private key, and reading output produced by the VM. Execution through the agent: requires `VM.GuestAgent.Unrestricted` |
| The VM powers itself off at the end of the job | The end of the job is visible without reading the VM; the maximum delay covers a failure | Report sent by the VM |
| No database | Forgejo and Proxmox already hold the state; a copy can be wrong after a failure | SQLite |
| Return to a snapshot | Fixed VMID, address and MAC; reduced Proxmox privileges | Clone then destroy: requires creating and deleting VMs |
| Runner registered at organization level | A stolen token can delete repositories (a backup restores them), but gives no access to the code | Token limited to specific repositories, with `write:repository`: it could change a workflow, and so reach the deployment secrets; list of repositories to maintain |
| Polling | Enough for a few jobs | Job webhooks: from Forgejo 17 according to the kuiper-forge documentation; polling would still be needed as a fallback |

## 14. To be proven before coding

Manual trials on a real VM, 2026-12-22 (Forgejo 15.0.14, Runner 13.3.0, Proxmox VE 9.3.1).

| No. | Hypothesis | Result |
|---|---|---|
| H1 | The four Proxmox privileges are enough for the whole cycle, including following tasks | **Proven.** Execution in the VM, snapshot, configuration and other VM refused (403) |
| H2 | The agent writes in `/run/capsulor/`, and the systemd unit triggers only once | **Proven**, after adding `ready` (§ 13) |
| H3 | The deposited token does not appear in the Proxmox logs | **Proven** (`journalctl`, `/var/log`), in clear text as well as in base64 |
| H4 | An organization runner executes the attempt targeted by `--handle` | **Proven**: with two waiting attempts, the newest was taken and the oldest stayed in the queue |
| H5 | The runner's name, `handle` included, is accepted and does not change during the job | **Proven** |
| H6 | The delay between the push and the start of the job is acceptable | **16 s** from the return to the clean state to the start of the job, plus 10 s at most for a cycle |
| H7 | The dedicated account sees and changes nothing outside its organization | Account, administration and repository refused (403); account member of a single organization |

## 15. Acceptance criteria for v1

- [x] A push starts a job without intervention, and the VM powers off at the end. *Real trial of 2026-12-22.*
- [x] A file left in the VM by a job is absent from the next job. *Real trial of 2026-12-22, with a control: without a reset, the file is still there.*
- [x] **After each of the failures P1 to P7, no job starts on a VM that was not reset.** *Simulated, each failure alone, then with Capsulor killed.*
- [x] Capsulor killed **between each step of § 4**, then started again: no VM on without a job, no orphan runner. *Simulated at each call; real trials just after the power-on and during a job.*
- [x] Two consecutive cycles do not launch the same attempt twice. *Automated tests.*
- [x] A `capsulor-…` runner of an unknown capsule or another scope is not deleted. *Automated tests.*
- [x] Forgejo or Proxmox unavailable for one hour: no repeated actions, normal recovery afterwards. *Simulated, with jobs of 10 seconds and 30 minutes; real trial of 2026-12-23, Forgejo stopped for 5 minutes.*
- [x] No token in Capsulor's logs. *Automated tests.*
- [x] A second capsule is added through the configuration alone. *Simulated, then real trial of 2026-12-25: two jobs at the same time on two VMs.*
