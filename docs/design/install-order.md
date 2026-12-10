# Install order

`install.sh` can stop between any two writes: a crash, a power loss or a reboot.
Every `trachuan-deploy` run builds `Updater` first, which validates
`/etc/trachuan/deploy-policy.json` before recovery runs. A policy the installed
updater refuses therefore fails every later run at `configuration`, recovery
never starts and Caddy stays closed.

**Invariant:** at every instant the policy on disk is one the installed updater
accepts and under which it verifies the previous release's manifest, because
recovery checks `journal.previous` against the policy on disk before the
restored `install.sh` publishes its own. Two publishes enforce it:

1. **Early, before the tools, election unit, updater switch and policy change.**
   `publish.py policy-early` asks the installed updater's own validator whether
   it accepts the candidate's policy, and publishes the policy when it does. A
   refusal (the validator raises `ValueError`) is the forward case with a new
   policy shape, so the step skips; so does a host with no installed updater
   pointer, or a pointer whose target is missing, which `install-updater.sh`
   replaces. Any other failure, such as an unreadable or broken installed tree,
   a pointer outside `updaters/<64 hex>/updater` or to something that is not a
   directory, or an I/O error, fails the install at this step. Packages, users,
   firewall rules, directories and the metrics and watch files come before it,
   and a rerun repeats them. The step runs the installed validator in a fresh
   `python3 -I` process and maps only its `ValueError` to a fixed status,
   because the released `publish.py policy` refuses with a traceback and exit 1,
   which a failure cannot be told from.
2. **Late, after the switch.** `publish.py policy` publishes the candidate's
   policy; it changes nothing when the early step already did.

Each updater must accept the previous release's policy and keep verifying the
previous release's manifest under it, and a release that adds a secret name
keeps the previous set valid. `deploy/testdata/policies/released/` holds the
`deploy-policy.json` of each tagged release whose policy differs from the newest
fixture, and `policy_released_test.py` and the Go
`TestPolicy_AcceptsEveryReleasedPolicy` assert that both validators accept every
file ([deploy runbook](../runbooks/deploy.md#release)).

`publish.py support-check` and `trachuan-deploy ingress-support --policy` both
load retained bundles under the candidate's `deploy-policy.json`, whatever the
policy on disk is, so the pre-check and the later step make the same plan
([install-time commands](ingress-recovery-rollout.md#install-time-commands)).
Both call one function, `candidate_policy`, which also requires a root-owned
file that is not group- or world-writable, so an unsafe copy is refused in
`support-check` before any change ([reinstall](../runbooks/reinstall.md)).

## Other inputs

- **Before the updater** (pinned tools, the election unit and drop-in, the
  metrics and watch files, `ingress-hold.py` and the provision files): each must
  work with the previous updater, because a crash leaves it running with them. A
  change its recovery cannot use, such as a cosign pin it cannot call, ships one
  release earlier in a form both accept. The tools stay here because
  `ingress-support` runs the pinned `cosign`.
- **After the updater** (the `trachuan-deploy` units, host scripts, host units
  and templates): the new updater must accept the previous form of each.

## Started by the previous updater

The installed updater, not the candidate's, starts the candidate's `install.sh`:
as root, `bash <dir>/install.sh <dir>` with `<dir>` the unpacked
`/srv/trachuan/bundles/<bundle sha256>`, in a new session, with the service
environment and no inherited descriptors, while it holds the
[deploy lock](deploy-lock.md) on its own open file description. Updaters up to
v0.1.66 (sequence 81) pass no `TRACHUAN_DEPLOY_LOCK_FD`; later ones pass that
description. Without it a fresh `flock -n` on the lock fails as busy.

`install.sh` started without the variable therefore first looks for a parent
that holds the lock. `updater/parent_lock.py find` reads the parent's
`/proc/<pid>/fd` and the `lock:` lines of its
[fdinfo](https://docs.kernel.org/filesystems/proc.html) for a description of the
lock file with an exclusive `FLOCK`. When it finds one, `borrow` pins the parent
with `pidfd_open`, checks it is still the parent, copies that same description
with
[`pidfd_getfd(2)`](https://man7.org/linux/man-pages/man2/pidfd_getfd.2.html)
(Linux 5.6), moves the copy above descriptor 2, requires a nonblocking `flock`
on it to succeed, and re-executes `install.sh` with `TRACHUAN_DEPLOY_LOCK_FD`
set. Every later step then runs as under a newer updater. A failed borrow exits
1 before any change, and the updater rolls back. With no holding parent (a
person running it) nothing changes: `install.sh` takes the lock itself or fails
on busy.

The copy needs ptrace access mode `PTRACE_MODE_ATTACH_REALCREDS`
([ptrace(2)](https://man7.org/linux/man-pages/man2/ptrace.2.html)): a caller
with the target's real, effective and saved user and group IDs passes without
`CAP_SYS_PTRACE` while the target is dumpable.
[Yama](https://docs.kernel.org/admin-guide/LSM/Yama.html) `ptrace_scope` 1 or 2
then also needs `CAP_SYS_PTRACE`, which the root deploy unit has; scope 3
refuses, and so does SELinux with `deny_ptrace` on. The borrow can be removed
once the floor stored on the host (`deploy_release_floor`) reads above 81, when
no host can run or return to an updater without the variable. A committed floor
above 81 is not enough: the host stores it only when the release that carries it
activates, and until then can still roll back to such an updater and let it run
the next install.

## What the previous updater runs after install

After `install.sh` returns, the same old process finishes the activation against
the new files, so these contracts stay compatible across one release:

- `render-units.sh <images.env> <quadlet dir> <user unit dir>` run as
  `trachuan`, with the old updater's image pins and the newly published policy.
- `provision-activator.sh --no-auth-tables` sent to `bash -s` in the PostgreSQL
  container after a PostgreSQL restart and again before migration.
- From v0.1.69 on, the installed `provision-auth-runtime.sh` sent to `bash -c`
  in the PostgreSQL container under the deploy hold: `hba check`, or `hba allow`
  under an operator hold, with `admin-portal-pg_hba.conf` on standard input,
  after the services stop and the PostgreSQL restart and before the migrate unit
  starts; then `disable` while no unit declares `auth_runtime_database_url`.
- The unit names it stops, restarts and starts, `Result` of the migrate unit,
  and the loopback and edge probes.
- Caddy's `ExecCondition`: the new `ingress-hold.py caddy`, run as `trachuan`,
  admits Caddy after the old updater removes `deploy-hold`, from the legacy
  election and capability files that `elect-ingress --installer` and
  `ingress-support` wrote during the install.
- Its own `state.json`, result files and `secrets-state.json`, which the next
  timer run, the new updater, reads and settles.
- Its corpus and frameworks phases. A no-op phase runs `provision-activator.sh`
  and catalog SQL; only a new or interrupted corpus operation calls the new
  server's `release-check`, in the legacy form without `--supported-recipes`,
  whose report the server keeps.

`released_activation_test.py` checks these for each
[pinned release](#pinned-releases) in a disposable arm64 Linux root
(`TRACHUAN_DISPOSABLE_HOST=1`, root in a container, run by the CI `activation`
job). The pinned release's own `install.sh` builds the host. The release is then
retained as the active one and reinstalled from its unpacked bundle, as on a
bootstrapped host, which seeds its ingress selection, and the stubbed services
start running, as in production. Its pinned updater activates the current bundle
under `UMask=0077`, and the new updater makes its next runs. The test asserts
whether that updater passed its lock descriptor or `install.sh` borrowed it.
Every script and helper runs for real. Stubs answer only for systemd, Podman and
PostgreSQL, firewalld, SELinux tools, package queries, the data mount, cgroup
delegation, the registry, cosign and Vault, and each refuses an argument form it
does not know. The PostgreSQL stub starts from the image-default `pg_hba.conf`
(seven rules, with the replication lines and `host all all all`) and models only
the production state, with no `auth_admin_portal` role and no operator hold, so
`hba check` replaces the file and answers `hba installed`; the test asserts that
answer, the order above and the replaced bytes. `auth_runtime_pg_test.py` covers
the operator-hold (exit 75) and configuration-error (exit 76) paths against real
PostgreSQL. `/etc/os-release` is written as Oracle Linux 9.8; the architecture
stays real. Both updaters run only their secrets and images phases: a corpus or
frameworks no-op reads the live catalog, pointer and activation tables, which a
stub could only invent. That part of the contract was checked by reading the
pinned code: a no-op phase runs `provision-activator.sh` (byte-identical to the
previous release's) and catalog SQL, and calls `release-check` only for a new or
interrupted corpus operation. `released_updater_test.py` runs the lock part for
every pin on every Linux test run, and for a withholding updater: the current
updater holding the lock without passing its descriptor, so the lock part of the
borrow stays tested after the last pin without the variable is deleted.

## Pinned releases

Each tagged release is pinned when it is tagged
([deploy runbook](../runbooks/deploy.md#release)):
`deploy/testdata/updaters/released/<tag>/` holds its `deploy/host` files,
byte-identical to the tag, without tests and test support: `*_test.py`,
`*-test.sh`, `updater/fixtures/` except `proof-manifest.json` (which
`install-updater.sh` installs), `check-mounts.py`, `metrics/__init__.py` and the
`updater/` modules that only tests import. `updater/released_pins.py` records
each pin's sequence, and `released_activation_test.py` records whether the early
step publishes the current policy under that pin's updater or is refused.

The released-updater tests run against every pin, and every pin must be at or
above the committed `release_floor` in `deploy/host/deploy-policy.json`, because
a host may still run, or return to, any release the floor admits. Once the
committed floor passes a pin's sequence, the tests fail until that pin is
deleted. Each activation needs a fresh root, so the test runs one pin per
container, named by `TRACHUAN_PREVIOUS_RELEASE=<tag>` (the newest pin when
unset), and the CI `activation` job starts one container for each pin that
`released_pins.py` lists.

An updater that withholds the descriptor has no pinned test of its activation of
a newer bundle or of its crash points once its last pin is deleted. That is
acceptable: such an updater can run again only through an operator rollback
below the new floor before the host stores it, which the
[deploy runbook](../runbooks/deploy.md#release) forbids, and once the floor is
stored the host refuses that rollback.

## Crash points

"Reads" is whether `Updater.__init__` passes. Each table names its roles: the
older release has the older policy shape, the newer one the newer shape.

**Forward from v0.1.66.** Installed: v0.1.66 (older). Candidate: the newer
release. The older updater refuses the newer policy.

| Point                    | Updater | Policy on disk | Reads                       |
| ------------------------ | ------- | -------------- | --------------------------- |
| before the early step    | older   | older's        | yes                         |
| early step refused, skip | older   | older's        | yes                         |
| after the switch         | newer   | older's        | yes, newer accepts released |
| after the late publish   | newer   | newer's        | yes                         |

**Forward between two new-order releases**, policy shape unchanged or gaining a
name. Installed: the older release. Candidate: the newer release.

| Point                          | Updater | Policy on disk                 | Reads                      |
| ------------------------------ | ------- | ------------------------------ | -------------------------- |
| before the early step          | older   | older's                        | yes                        |
| early step, unchanged shape    | older   | newer's (older accepted it)    | yes                        |
| early step, gains a name, skip | older   | older's                        | yes                        |
| after the switch               | newer   | newer's, or older's if skipped | yes, newer accepts older's |
| after the late publish         | newer   | newer's                        | yes                        |

**Rollback to a new-order release.** Installed: the newer release. Candidate:
the older release, so the early step publishes the older policy.

| Point                  | Updater | Policy on disk              | Reads |
| ---------------------- | ------- | --------------------------- | ----- |
| before the early step  | newer   | newer's                     | yes   |
| early step             | newer   | older's (newer accepted it) | yes   |
| after the switch       | older   | older's                     | yes   |
| after the late publish | older   | older's                     | yes   |

**Rollback to v0.1.66.** Installed: the newer release. Candidate: v0.1.66
(older), whose own `install.sh` runs in its old order under the newer updater.

| Point                   | Updater | Policy on disk | Reads                       |
| ----------------------- | ------- | -------------- | --------------------------- |
| before v0.1.66's policy | newer   | newer's        | yes                         |
| after v0.1.66's policy  | newer   | v0.1.66's      | yes, newer accepts released |
| after v0.1.66's updater | v0.1.66 | v0.1.66's      | yes                         |

A fresh host has no installed updater: the early step skips, nothing needs
recovery, and the late publish writes the policy.
