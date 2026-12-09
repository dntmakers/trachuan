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
