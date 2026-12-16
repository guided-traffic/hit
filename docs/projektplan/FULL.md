# hit: full project plan

Status: **approved on 2026-12-16**. Work starts with [M0](#m0-foundation).

hit (Ha gIT) is a drop-in, highly available replacement for a single Gitaly server in a
self-managed GitLab. It is a Go proxy that writes every change to several unmodified Gitaly
servers and confirms it only when at least two of them have it on disk.

- [Goals](#goals)
- [Decisions](#decisions)
- [Architecture in brief](#architecture-in-brief)
- [Upstream facts this plan relies on](#upstream-facts-this-plan-relies-on)
- [Milestones and gates](#milestones-and-gates)
- Tickets: [M0](#m0-foundation) · [M1](#m1-transparent-proxy) · [M2](#m2-write-protocol-and-state-store) · [M3](#m3-synchronous-replication) · [M4](#m4-failure-handling-and-recovery) · [M5](#m5-kubernetes-and-zero-downtime-upgrades) · [M6](#m6-backup-and-restore) · [M7](#m7-migration) · [M8](#m8-hardening-and-10)
- [Not in 1.0](#not-in-10)
- [Risks](#risks)

## Goals

| # | Goal | Measured by |
|---|---|---|
| 1 | A confirmed push survives the loss of any one node, also during an upgrade | Fault suite: 0 confirmed pushes lost (HIT-407) |
| 2 | Planned upgrades of hit, Gitaly and the Kubernetes nodes do not interrupt users | Load test during each upgrade: 0 failed Git operations (HIT-504 to HIT-506) |
| 3 | GitLab cannot tell hit from Gitaly | Gitaly's own test suite and a real GitLab run through hit (HIT-106, HIT-107) |
| 4 | Moving to hit and back is simple and can be done one repository at a time | Both directions tested under load (HIT-704) |
| 5 | Backups go to S3 automatically and can be restored without hit | Restore drill with stock Gitaly (HIT-605) |
| 6 | GitLab's own backup and restore work unchanged | HIT-601 |

### What hit does not promise

- If all current copies of a repository are lost at once, the last S3 backup is what remains.
- A push that is running while a server crashes can fail and must be repeated. After such an error
  the push may or may not have been applied, as with a stock Gitaly.
- A clone that runs longer than the drain limit is cut off during an upgrade.
- A bug in Git or Gitaly itself runs on every copy. Only backups protect against that.

## Decisions

All decided on 2026-12-16.

| Topic | Decision |
|---|---|
| Language | Go |
| Storage engine | Unmodified Gitaly from GitLab's own image, no fork |
| Copies | 3, of which at least 2 must confirm every write |
| Fewer than 2 current copies | Writes pause, reads continue. There is no switch to turn this off |
| State store | PostgreSQL 18.7 on CloudNativePG with synchronous replication |
| Supported GitLab versions | Current minor and the two before it (today 19.5 to 19.7) |
| Platform for 1.0 | Kubernetes with the official GitLab Helm chart, Community and Enterprise Edition |
| Default backup interval | 15 minutes, configurable |
| Acceptance numbers | As written in the tickets. If measurements show that one is unrealistic, it is raised and decided, not changed silently |
| CI | Modelled on valkey-operator, on our own runners only. Every check is a `make` target and also runs locally. Further automation needs the maintainer's approval |
| Dependency updates | Renovate, on our own runners. Merges by itself when all checks are green, except major versions and Gitaly. Normal updates wait 7 days after their release, security updates do not |
| Versions | Only 0.x until 1.0, also for breaking changes. A new major version is released only after the maintainer's explicit approval |
| Compatibility before 1.0 | None. We assume that nobody uses hit yet, so there are no migrations and no deprecated settings |
| Interface to GitLab | hit looks like one ordinary Gitaly. GitLab needs no change but address and token |
| Gitaly's hook RPCs | Rejected for clients. Only Gitaly's own `gitaly-hooks` uses them, over a local socket |
| Licence | Apache-2.0 for hit. Code from `ee/` and from GitLab's Gitway proxy is off limits |

## Architecture in brief

```mermaid
flowchart LR
  GL["GitLab<br/>Rails, Workhorse, Shell, Toolbox"] -->|"Gitaly gRPC, TLS"| HIT["hit<br/>2 or more pods"]
  HIT -->|"state, locks, journal"| PG[("PostgreSQL<br/>CNPG, synchronous")]
  HIT --> G0["Gitaly 0<br/>own PVC"]
  HIT --> G1["Gitaly 1<br/>own PVC"]
  HIT --> G2["Gitaly 2<br/>own PVC"]
  G0 & G1 & G2 -->|"Gitaly backup format"| S3[("S3")]
```

**Terms.** A *copy* is one repository on one Gitaly node. It is *current* when it contains every
confirmed write. The *epoch* is a counter per repository that goes up whenever its set of current
copies changes.

**Write path.** One RPC can contain several Git reference transactions. Each one goes through these
steps, using the voting protocol that Gitaly already has for Praefect:

1. **`preparing`**: hit takes the write lock for the repository. Nothing is locked on disk yet.
2. **`prepared`**: every current copy has locked its refs and votes. All votes must match.
   - Votes differ: abort everywhere. Nothing was changed. The repository is queued for verification.
   - A copy is unreachable or fails: it is marked outdated in PostgreSQL (epoch + 1), then the write
     goes on if at least 2 copies are left. Otherwise it is aborted.
3. **Journal**: hit records the write and its participants in PostgreSQL, but only if the epoch is
   unchanged. Only then does it release the votes.
4. **`committed`**: each copy confirms. A copy that does not confirm is marked outdated.
5. hit clears the journal entry, signals the post-receive hook, and returns success if at least
   2 copies confirmed.

**Rebuildable state.** PostgreSQL holds no Git data. If it is lost, hit starts with an empty database
and compares all copies (HIT-406). It is never restored from a backup, because an old state could
declare an outdated copy current.

**Original paths.** Repositories keep the relative path GitLab uses. Each PVC therefore stays a normal
Gitaly data directory, which is what makes leaving hit simple.

## Upstream facts this plan relies on

Checked in the source on 2026-12-16, unless marked otherwise.

| Fact | Where | Consequence |
|---|---|---|
| Praefect on Kubernetes is beta, not recommended for production. On VMs it is generally available | [GitLab docs](https://docs.gitlab.com/administration/gitaly/kubernetes/) | hit's reason to exist |
| With one current secondary, Praefect lets the primary commit alone | [`registerTransaction`][coord], 19.7.0-rc3 | hit always requires 2 copies |
| Praefect 19.x journals pending writes and recovers them at startup | [`recovery.go`][recovery], 19.7.0-rc3 | Praefect got better. HIT-109 measures what is left |
| The `preparing` vote phase prevents lock deadlocks between copies. It needs the hook phase from Git 2.54 | [`serialized_writes.md`][serialized] | hit uses it. Present in 19.5.11, 19.6.4 and 19.7.0 |
| Only the copy marked as primary runs hooks and reports a push to GitLab. Without transaction metadata, every copy considers itself primary | `internal/gitaly/hook/transactions.go` | hit never sends a write to several copies without it (HIT-302) |
| The primary can wait for `SignalPostReceiveReady` before it reports. The feature flag for this is off by default | `ff_praefect_post_receive_signal.go`, 19.5 to 19.7 | hit turns the flag on itself (HIT-306) |
| `CalculateChecksum` covers refs and `HEAD` only, not hooks or config | `calculate_checksum.go` | Verification needs more than this RPC (HIT-404) |
| `ReplicateRepository` copies refs, objects, custom hooks and config, and refuses equal storage names | `replicate.go` | Each node needs its own storage name, hit rewrites it |
| `CreateObjectPool` and `DeleteObjectPool` take no part in voting | `coordinator.go` | Forks need their own handling (HIT-305) |
| Server-side backup accepts a `path_prefix` | `proto/repository.proto`, 19.5 to 19.7 | hit's backups stay apart from GitLab's (HIT-602) |
| The Raft replacement for Praefect was closed. A new S3 backend is in development, its S3 part under the EE licence | [epic 8903](https://gitlab.com/groups/gitlab-org/-/epics/8903), [epic 21711](https://gitlab.com/groups/gitlab-org/-/epics/21711) | See [Risks](#risks) |

[coord]: https://gitlab.com/gitlab-org/gitaly/-/blob/5c2884e13709f714572671a670087137bb07d623/internal/praefect/coordinator.go
[recovery]: https://gitlab.com/gitlab-org/gitaly/-/blob/5c2884e13709f714572671a670087137bb07d623/internal/praefect/recovery.go
[serialized]: https://gitlab.com/gitlab-org/gitaly/-/blob/5c2884e13709f714572671a670087137bb07d623/doc/serialized_writes.md

## Milestones and gates

| Milestone | Result | Tickets | Needs |
|---|---|---|---|
| **M0** Foundation | Repository builds, upstream code is pinned, every RPC is classified | 3 | – |
| **M1** Transparent proxy | GitLab works through hit with one Gitaly | 9 | M0 |
| **Gate G1** | Compatible? And is hit still better than Praefect 19.x? | | M1 |
| **M2** Write protocol and state store | Protocol is specified and model-checked, database is ready | 5 | M0, may overlap M1 |
| **M3** Synchronous replication | Every write lands on all current copies | 8 | G1, M2 |
| **M4** Failure handling and recovery | Any single failure is survived and repaired | 7 | M3 |
| **Gate G2** | No confirmed push lost in the fault suite | | M4 |
| **M5** Kubernetes and upgrades | Helm chart, upgrades without interruption | 7 | G2 |
| **M6** Backup and restore | Automatic S3 backups, tested restore | 5 | M4, may overlap M5 |
| **M7** Migration | In, out and emergency exit | 4 | M5 |
| **Gate G3** | Ready for a pilot with a few real repositories | | M5, M6, M7 |
| **M8** Hardening and 1.0 | Security, performance, docs, pilot, release | 6 | G3 |

**A ticket is done when** its own criteria are met, unit tests and linter pass, documentation for
changed behaviour is updated in the same change, and no unverified claim is left in that
documentation.

### Gate criteria

- **G1**: HIT-106 and HIT-107 pass on all supported versions. The HIT-109 report is judged by the
  maintainer: continue, or use Praefect instead. There is no automatic stop, even if Praefect meets
  every goal. Easy migration back and built-in backups count as well.
- **G2**: HIT-407 reports 0 lost confirmed pushes and 0 undetected differences between copies in at
  least 1,000 injected faults.
- **G3**: upgrades, restore and migration all pass under load, and the security review has no open
  critical finding.

---

## M0 Foundation

### HIT-001 Project skeleton

Set up a repository that builds, tests and ships an image.

- [ ] Go module, `cmd/hit`, configuration loading with validation
- [ ] Makefile targets: `build`, `test`, `lint`, `image`
- [ ] Minimal container image that runs as non-root with a read-only root file system

**Done when** all targets pass locally and the image starts and reports its version.

### HIT-002 Pin upstream code

Use Gitaly's public Go packages (`proxy`, `client`, `auth`, `streamio`, protobuf bindings) as a normal
dependency. They are enough for M1, including sidechannels. Copying internal packages is only needed
for voting and moved to HIT-301.

- [x] Gitaly's module resolves as a dependency
- [x] `make licences`: nothing from `ee/` is used

**Done when** a version bump is one command. **Needs** HIT-001.

### HIT-003 RPC catalogue and compatibility guard

Decide for every RPC how hit handles it, and notice when GitLab adds one.

- [x] Catalogue in `internal/rpc`, built from the protobuf annotations and an explicit list of all writes
- [x] The tests fail if an RPC is not classified. `make compat` runs them for the supported versions
- [x] `make compat` checks that the Git in GitLab's image supports the `preparing` hook phase

**Done when** the catalogue covers all supported versions and a made-up RPC breaks the build.
**Needs** HIT-002.

---

## M1 Transparent proxy

One Gitaly behind hit, no replication. Proves compatibility before we invest in replication.

### HIT-101 Server, TLS and authentication

- [ ] gRPC listeners with and without TLS, certificate reload without restart
- [ ] Verify the GitLab token and use a separate token towards Gitaly
- [ ] gRPC health service, connection pool with keepalive to Gitaly

**Done when** Rails, Workhorse and GitLab Shell connect with nothing changed but address and token, and a
wrong token is rejected. **Needs** HIT-001.

### HIT-102 Forward requests and rewrite storage names

- [ ] Forward unary and streaming RPCs without buffering whole messages
- [ ] Rewrite the storage name in requests, including the second repository of pool RPCs
- [ ] Rewrite it back in responses that contain one
- [ ] Pass metadata, deadlines, cancellation and error details through unchanged
- [ ] Reject RPCs that the catalogue rejects or does not know. At startup, warn if the connected Gitaly
      offers RPCs that hit does not know (gRPC reflection)
- [ ] Remove the feature flags `new_repo_mvcc_backend` and `mvcc_migration` from requests until hit
      supports that storage format

**Done when** a recorded request and response are identical with and without hit, apart from the
storage name. **Needs** HIT-003, HIT-101.

### HIT-103 Sidechannel for clone and fetch

Clone traffic does not flow through gRPC messages but through a second channel on the same connection.

- [ ] Proxy `PostUploadPackWithSidechannel` and `SSHUploadPackWithSidechannel`
- [ ] Handle half-closed connections, slow clients and cancelled clones
- [ ] Throughput test against a direct connection

**Done when** clones over HTTPS and SSH work for a repository of several GB with constant memory use in
hit. **Needs** HIT-102.

### HIT-104 Calls between Gitaly servers

GitLab tells a Gitaly where to fetch other repositories from (`gitaly-servers` metadata). This is used
for forks and repository moves.

- [ ] Let Gitaly nodes reach hit, and other storages reach hit, as a source
- [ ] Test `CreateFork`, `ReplicateRepository` and `FetchInternalRemote` in both directions

**Done when** a repository can be moved between a stock Gitaly and hit in both directions.
**Needs** HIT-102.

### HIT-105 Server-wide RPCs

- [ ] `ServerInfo`, `DiskStatistics`, `ReadinessCheck`: one answer for the storage, not per node
- [ ] `ServerSignature`: check that all nodes have the same commit signing key
- [ ] `WalkRepos` and `FindRemoteRepository`

**Done when** GitLab's admin pages and `gitlab:gitaly:check` show a healthy storage. **Needs** HIT-102.

### HIT-106 Run Gitaly's test suite through hit

Gitaly can run its tests through Praefect (`make test-with-praefect`). We replace Praefect with hit at
that point.

- [ ] Patch for the test server that starts the hit binary
- [ ] Review the 35 places where tests behave differently with Praefect. Many expect Praefect's own
      repository paths, which hit does not use
- [ ] List the 70 calls in 33 files that bypass the proxy. They do not test hit, so say so in the report
- [ ] CI matrix over all supported versions

**Done when** the suite passes, and each skipped test has a written reason. **Needs** HIT-102 to HIT-105.

### HIT-107 End-to-end test with a real GitLab

- [ ] GitLab Community Edition in a local Kubernetes cluster, official chart, hit as external storage
- [ ] Scenarios: push and clone over HTTPS and SSH, web editor, merge, rebase, tags, wiki, snippets, LFS,
      fork, protected branch, server hook, CI pipeline after push, project deletion
- [ ] Run on all supported versions

**Done when** all scenarios pass without a GitLab setting beyond the storage address. **Needs** HIT-106.

### HIT-108 Fault test harness

Built before replication exists, so it is not shaped by our own implementation.

- [ ] Load generator that records every confirmed push, outside the cluster under test
- [ ] Checker: is each confirmed push readable, and is it present on at least 2 copies?
- [ ] Faults: kill and freeze a process, cut the network one-way and two-way, full disk, slow disk,
      PostgreSQL failover, clock jump
- [ ] Reproducible runs from a seed

**Done when** the harness finds a deliberately built-in data loss bug. **Needs** HIT-001.

### HIT-109 Baseline: Praefect 19.x in the same test

- [ ] Run Praefect on Kubernetes through HIT-108, including a rolling upgrade
- [ ] Compare with the goals of this plan and write a short report with a recommendation

**Done when** the report allows the decision at gate G1. **Needs** HIT-108.

---

## M2 Write protocol and state store

### HIT-201 Specify the write protocol

Turn [the write path](#architecture-in-brief) into an exact specification (architecture decision record).

- [ ] States of a repository and a copy, all transitions, all invariants
- [ ] How long hit may hold a vote, and how long another hit pod waits before it takes over a write.
      A frozen pod must not release a vote after the takeover
- [ ] Reads while PostgreSQL is unreachable: how old may the answer be?
- [ ] Several reference transactions in one RPC, and partial success
- [ ] What the client sees in each failure case

**Done when** every failure in HIT-108 has a defined outcome.

### HIT-202 Model-check the protocol

- [ ] TLA+ model with 3 copies, 2 hit pods, crashes, pauses and lost messages
- [ ] Invariants: a confirmed write is on at least 2 current copies. A copy marked current contains every
      confirmed write
- [ ] Run in CI when the model changes

**Done when** the model checker finds no violation and does find one if the epoch check is removed.
**Needs** HIT-201.

### HIT-203 Database schema and migrations

- [ ] Tables: nodes, repositories (epoch), copies, write journal, write locks, hit instances, backup runs
- [ ] Migrations that two adjacent hit versions can use at the same time. Upgrades depend on this
- [ ] One command to create the database and its least-privilege role

**Done when** the old version keeps running through every migration test. **Needs** HIT-201.

### HIT-204 Behaviour towards PostgreSQL

- [ ] At startup and after each reconnect: refuse writes if synchronous replication is off
- [ ] Force `synchronous_commit = on` for every session
- [ ] During a failover, pushes wait for a configurable time instead of failing at once
- [ ] Treat a lost connection during commit as "unknown" and read the state again

**Done when** a failover under load leads to delayed pushes but no wrong state. **Needs** HIT-203.

### HIT-205 CloudNativePG reference setup

- [ ] Manifest: 3 instances, PostgreSQL 18.7 pinned, `method: any`, `number: 1`,
      `dataDurability: required`, `failoverQuorum: true` (off by default, and not visible from SQL)
- [ ] TLS with certificate verification
- [ ] Tests: loss of the primary, loss of two instances, minor upgrade, switchover
- [ ] Document why this database is not restored from a backup

**Done when** the manifest passes these tests and the documentation names `failoverQuorum` as required.

---

## M3 Synchronous replication

### HIT-301 Transaction coordinator

- [ ] Copy Gitaly's internal `backchannel` and `sidechannel` packages with a script, keep their licence
- [ ] Voting service on the connection that Gitaly opens back to hit
- [ ] Rule: all current copies must agree, at least 2 must take part
- [ ] `preparing`, `prepared`, `committed` and `synchronized` phases, stop and cancel
- [ ] Per-repository write lock with expiry in PostgreSQL

**Done when** parallel pushes to overlapping branches neither deadlock nor leave copies different.
**Needs** G1, HIT-204.

### HIT-302 Send writes to all copies

- [ ] Duplicate the request stream to all current copies, with limits for a slow copy
- [ ] The answer comes from the primary. Errors of other copies never reach the client
- [ ] Exactly one copy is marked as primary. Only it runs hooks and reports the push to GitLab
- [ ] Never send a write to several copies without transaction metadata: each would report the push

**Done when** all voting write RPCs produce identical refs on 3 copies. **Needs** HIT-301.

### HIT-303 Write journal

- [ ] Record participants before votes are released, only if the epoch is unchanged
- [ ] Clear after all copies confirmed or were marked outdated
- [ ] Metric and alert for old entries

**Done when** killing hit at each step leaves either no change or a journal entry. **Needs** HIT-301.

### HIT-304 Create, delete and other special writes

- [ ] Create, fork, import and restore: register the repository, clean up after a failed attempt
- [ ] `RemoveRepository`: an outdated copy must not come back later
- [ ] Maintenance RPCs (`OptimizeRepository`, `PruneUnreachableObjects`): run on every copy without voting
- [ ] Every write RPC in the catalogue has a test on 3 copies

**Done when** no write RPC is left without a test. **Needs** HIT-302.

### HIT-305 Forks and object pools

Forks share objects with their parent through a pool. This is the hardest part, because creating and
deleting a pool takes no part in voting.

- [ ] Run pool creation and deletion under the write lock and compare the copies before confirming
- [ ] Order: a pool must exist on a node before a repository linked to it
- [ ] Never prune objects from a pool while a fork on an outdated copy needs them
- [ ] Decide on Gitaly's optional per-node pool database (`pool_metadata`): keep it off or keep it in sync

**Done when** forking, syncing, unlinking and deleting under faults never leads to a missing object.
**Needs** HIT-304.

### HIT-306 Post-receive signal

Gitaly holds back the notification to GitLab until the coordinator allows it. Without the signal, a
pipeline could read a commit from a copy that does not have it yet.

- [ ] Turn on the feature flag `praefect_post_receive_signal` in requests to the nodes, it is off by default
- [ ] Send `SignalPostReceiveReady` after at least 2 copies confirmed, with the failure flag otherwise
- [ ] Count the notifications at a fake GitLab API: exactly 1 per push, also with 3 copies, and never 2
      under faults
- [ ] If the primary dies after the commit but before the report, GitLab hears nothing. Repeating the push
      does not help, because Git finds nothing new. Decide whether hit reports it from the journal

**Done when** a push starts exactly one pipeline, and that pipeline always finds its commit. **Needs** HIT-303.

### HIT-307 Mark copies as outdated

- [ ] Rules from HIT-201: when to mark a copy and when to abort the write instead
- [ ] Writes pause below 2 current copies, with a clear message in the Git client
- [ ] The change is saved in PostgreSQL before the write is confirmed

**Done when** a dead secondary does not make a push fail, and a lone copy accepts no write.
**Needs** HIT-303.

### HIT-308 Read routing

- [ ] All reads go to the primary. If its copy is outdated, to another current copy
- [ ] Never read from an outdated copy
- [ ] No load distribution in 1.0. It caused stale reads in Praefect

**Done when** a read right after a confirmed push always returns the new state. **Needs** HIT-307.

---

## M4 Failure handling and recovery

### HIT-401 Detect failures and switch the primary

- [ ] Health checks with separate limits for "slow" and "down"
- [ ] Choose a new primary among nodes with current copies, protected against two primaries
- [ ] Planned switch without failed requests

**Done when** new requests work again within 10 seconds after a node dies.
**Needs** HIT-308.

### HIT-402 Take over writes of a crashed hit pod

- [ ] Another running pod takes over open journal entries, not only a restarted one
- [ ] Wait until the old pod can no longer release votes
- [ ] Compare copies, keep the state that was committed, repair the others

**Done when** freezing a hit pod for longer than the takeover time and waking it up causes no
difference between copies. **Needs** HIT-303, HIT-401.

### HIT-403 Bring outdated copies up to date

- [ ] Copy with `ReplicateRepository` while writes continue, then a short write pause for the last step
- [ ] Mark as current only after the comparison from HIT-404
- [ ] Limits for parallel work and bandwidth, recently used repositories first
- [ ] Fill an empty new node

**Done when** an empty node becomes current under load, and no push waits longer than 2 seconds
for it. **Needs** HIT-401, HIT-404.

### HIT-404 Compare copies

- [ ] Compare refs, `HEAD`, custom hooks and the relevant config, not only `CalculateChecksum`
- [ ] Check in the background that all referenced objects exist (`Fsck`), with a load limit
- [ ] Show the age of the last check per repository

**Done when** a damaged ref, hook or object on one copy is found. **Needs** HIT-302.

### HIT-405 Resolve differences

- [ ] Never delete automatically what only one copy has. Keep it aside first
- [ ] Repair automatically only if the journal or epoch proves which copy is right
- [ ] Commands: `hit repo status`, `verify`, `resync`, `accept`

**Done when** an administrator can resolve every blocked state from the documentation alone.
**Needs** HIT-404.

### HIT-406 Rebuild an empty database

- [ ] Find all repositories on all nodes (`WalkRepos`) and compare the copies
- [ ] All equal: current. Different: read-only until resolved
- [ ] Show progress and unlock repository by repository

**Done when** hit works again after the database was deleted, without a wrong "current" mark.
**Needs** HIT-404, HIT-405.

### HIT-407 Full fault suite

- [ ] All faults from HIT-108 in combination, also during resync, primary switch and fork operations
- [ ] Nightly run in CI, seed of each failure is kept
- [ ] Report for gate G2

**Done when** the criteria of gate G2 are met. **Needs** all of M4.

---

## M5 Kubernetes and zero-downtime upgrades

### HIT-501 Helm chart

- [ ] hit as a Deployment, Gitaly as a StatefulSet with GitLab's image and one PVC per node
- [ ] Each Gitaly on its own Kubernetes node, optional spread over zones, disruption budget of 1
- [ ] Network policy: only hit may reach Gitaly. A write that bypasses hit would break the copies
- [ ] cert-manager and Prometheus integration, both optional

**Done when** hit and GitLab's official chart can be installed side by side with only the storage
address and token configured. **Needs** G2.

### HIT-502 Tie pod readiness to replication

- [ ] hit sets a readiness gate on a Gitaly pod once all its copies are current
- [ ] Kubernetes then waits by itself, for rolling updates and for node drains
- [ ] Minimal permissions: only the status of pods in hit's own namespace

**Done when** a rolling update never takes down a second node while a copy is outdated.
**Needs** HIT-403, HIT-501.

### HIT-503 Drain a Gitaly node

- [ ] Move the primary away, stop new requests, let running ones finish up to a limit
- [ ] Shutdown sequence and grace period in the chart

**Done when** a clone that is running when the update starts finishes normally within the limit.
**Needs** HIT-401, HIT-501.

### HIT-504 Upgrade hit

- [ ] Drain hit pods: clients move to another pod, running transfers finish
- [ ] Two adjacent versions run side by side, including database and journal
- [ ] Test upgrade and rollback between releases

**Done when** 0 Git operations fail during upgrade and rollback under load.
**Needs** HIT-203, HIT-402, HIT-501.

### HIT-505 Upgrade Gitaly together with GitLab

- [ ] Define and document the order: Gitaly nodes in hit first, then GitLab
- [ ] Test mixed versions: copies of two adjacent versions must vote the same
- [ ] Test each supported minor upgrade, and a rollback of the Gitaly version

**Done when** 0 Git operations fail during the Gitaly part of a GitLab upgrade under load.
**Needs** HIT-502, HIT-503.

### HIT-506 Maintain Kubernetes nodes and disks

- [ ] Drain each node in turn, as a Kubernetes upgrade does
- [ ] Replace a node with an empty disk, enlarge disks

**Done when** both work under load with 0 failed Git operations. **Needs** HIT-502, HIT-503.

### HIT-507 Metrics, alerts and dashboard

- [ ] Metrics: current copies per repository, paused writes, vote time, journal age, resync progress
- [ ] Alerts, each with a runbook entry
- [ ] Grafana dashboard, logs with GitLab's correlation ID

**Done when** each fault in HIT-407 triggers a matching alert. **Needs** HIT-407.

---

## M6 Backup and restore

### HIT-601 GitLab's own backup and restore

- [ ] Backup and restore with GitLab's tools, both through the client and server-side to S3
- [ ] Restore writes to all copies
- [ ] Test on all supported versions, with forks, wikis and snippets

**Done when** a GitLab backup taken with hit restores into a GitLab without hit, and the other way
round. **Needs** HIT-304.

### HIT-602 Automatic backups

- [ ] Back up changed repositories regularly with `BackupRepository`, default every 15 minutes
- [ ] Run on a current copy that is not the primary
- [ ] Own `path_prefix`, so hit and GitLab never build on each other's incremental backups
- [ ] Start a new full chain regularly, so old ones can expire
- [ ] Metric and alert: age of the last successful backup per repository

**Done when** each change is in S3 within the configured time, also after a node failure.
**Needs** HIT-404.

### HIT-603 Protect the backups

- [ ] S3 credentials exist only on the Gitaly nodes, hit does not get any
- [ ] Documented bucket setup: versioning, object lock, expiry that never breaks an incremental chain
- [ ] Encryption at rest, with a note that the bucket contains all source code
- [ ] Reminder: a full GitLab restore also needs its database and secrets

**Done when** a stolen Gitaly credential cannot delete old backups. **Needs** HIT-602.

### HIT-604 Restore tool

- [ ] Restore one repository or all of them, at a chosen time
- [ ] Dry run that shows what would change. Never overwrite an existing repository without an explicit flag
- [ ] Works when hit's database is empty

**Done when** one repository and a complete storage have been restored. **Needs** HIT-602.

### HIT-605 Restore drill

- [ ] Nightly CI: back up, delete everything, restore, compare every ref
- [ ] Second run with stock Gitaly only, without hit

**Done when** both runs are green and their duration is recorded. **Needs** HIT-604.

---

## M7 Migration

Uses GitLab's documented [repository move API](https://docs.gitlab.com/administration/operations/moving_repositories/).
hit is added as a second storage. Each repository is read-only while it is being moved. GitLab always
requires a storage named `default`, so a migrated installation keeps its old Gitaly as an empty
`default`. New installations can use hit as `default` from the start.

### HIT-701 Migrate to hit

- [ ] Preflight check: versions, free space, connection in both directions, storage weights
- [ ] Runbook and script: a few test projects first, then the rest. Projects, snippets and group wikis
      have separate APIs (group wikis exist only in Premium and Ultimate)
- [ ] Progress, retry of failed moves, final check that nothing is left behind

**Done when** an installation has been moved completely and all refs match. **Needs** HIT-104, M5.

### HIT-702 Migrate back

- [ ] Same process in the other direction, with the same checks

**Done when** an installation moved to hit and back is identical to the original. **Needs** HIT-701.

### HIT-703 Emergency exit without hit

- [ ] Find the node whose copies are all current, also when hit and PostgreSQL are down
- [ ] Start a stock Gitaly on its PVC and point GitLab to it
- [ ] Return to hit afterwards without using the now outdated nodes

**Done when** the runbook has been carried out with hit and its database destroyed. **Needs** HIT-501.

### HIT-704 Migration under load

- [ ] Both directions with the load generator and the checker from HIT-108
- [ ] Measure how long a repository is read-only, depending on its size
- [ ] Interrupt and resume at any point

**Done when** no confirmed push is lost and the measured times are documented.
**Needs** HIT-701, HIT-702.

---

## M8 Hardening and 1.0

### HIT-801 Security review

- [ ] `SECURITY_ARCHITECTURE.md`: trust boundaries, tokens, permissions, remaining risks
- [ ] Review: token rotation without interruption, TLS defaults, untrusted repository paths, log contents
- [x] Dependency and image scanning in CI

**Done when** no critical or high finding is open.

### HIT-802 Performance

- [ ] Compare with a single Gitaly: push, clone, merge, many small pushes to one repository
- [ ] Measure cost: each write runs on 3 nodes and needs several synchronous database commits
- [ ] 7-day endurance run. Publish sizing guidance

**Done when** the results are published and regressions fail CI.

### HIT-803 Documentation

- [ ] `README.md` and `DEVELOPER.md`
- [ ] Runbooks: install, upgrade, migrate, restore, resolve differences, emergency exit
- [ ] Someone who did not build hit follows them successfully

**Done when** that test run needed no help.

### HIT-804 Release process

- [ ] Semantic versions, signed images, SBOM, chart publication, changelog
- [ ] Published matrix of hit, GitLab and PostgreSQL versions

**Done when** a release candidate was built by CI alone.

### HIT-805 Follow GitLab's monthly releases

- [ ] Automatic pull request for each Gitaly release, with the complete compatibility suite
- [ ] Alert when the voting protocol or one of the copied packages changes
- [ ] Drop versions GitLab no longer maintains

**Done when** one GitLab release went through this process.

### HIT-806 Pilot and 1.0

- [ ] A few non-critical repositories first, with GitLab's own backup running in parallel
- [ ] During the pilot: one hit upgrade, one GitLab upgrade, one restore, one migration back
- [ ] Extend step by step, then release 1.0

**Done when** 30 days passed without data loss or a blocked repository that needed a code fix.
**Needs** HIT-801 to HIT-805.

---

## Not in 1.0

Distributing reads over copies, several storages per hit installation, automatic scaling, an operator
with its own resource types, installation outside Kubernetes, GitLab Geo, GitLab's new MVCC storage
format.

## Risks

| Risk | Effect | Response |
|---|---|---|
| GitLab removes the voting protocol once its new backend is ready | hit cannot support newer versions | HIT-805 warns early. Migration back always works (HIT-702) |
| GitLab's new backend becomes good enough for self-managed installations | Less need for hit | Check at every gate. Its S3 part needs an EE subscription, so Community Edition still benefits from hit |
| Praefect on Kubernetes matures | Same | HIT-109 and gate G1 |
| An error in our write protocol | Data loss | Model check (HIT-202), fault tests (HIT-407), independent backups (HIT-602) |
| Forks and object pools behave unexpectedly | Missing objects in forks | Own ticket with fault tests (HIT-305) |
| Upstream tests assume Praefect's paths | HIT-106 takes longer | Review these 35 places first |
| PostgreSQL loses its synchronous standbys | Pushes pause | Intended. Alert and documentation (HIT-205, HIT-507) |
