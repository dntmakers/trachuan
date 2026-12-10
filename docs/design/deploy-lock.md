# Deploy lock

`/run/trachuan-deploy.lock` serializes every host command that changes a
release, the ingress projection or the election: updater `run`, `bootstrap` and
`proof`, `install.sh`, `install-closed.sh`, `install-updater.sh`, and the
install-time commands `publish.py support-check`, `publish.py ingress-withdraw`,
`ingress-support`, `elect-ingress`, `hold reconcile` and `hold clear deploy`. It
is a root `0600` regular file in `/run`; every opener checks that before it
flocks, and refuses `unsafe deploy lock` otherwise. The
[deploy runbook](../runbooks/deploy.md#when-the-updater-stops) gives the repair.

## Inherited descriptor

When `TRACHUAN_DEPLOY_LOCK_FD` is set, the command checks that the descriptor
and `/run/trachuan-deploy.lock` are the same root `0600` regular file and flocks
that inherited descriptor, which the parent already holds. It never opens a
second description of the lock file, which a nonblocking flock would refuse as
busy. The value must be a decimal number with no sign or leading zero, greater
than 2 (`^[1-9][0-9]*$` and above 2); `install-steps.sh`, `install-updater.sh`
and `deploy_ingress_deploy_lock.py` apply this one rule and refuse any other
value. Without the variable a command opens and flocks the path itself and fails
on busy. `install.sh` first looks for a parent that holds the lock and, if one
does, re-runs itself with that description
([started by the previous updater](install-order.md#started-by-the-previous-updater)).
The updater's `run`, `bootstrap` and `proof` open the lock through the same
check, without the variable.

`install.sh` run by hand first creates the lock as a root `0600` regular file if
it is missing, takes it nonblocking and exports `TRACHUAN_DEPLOY_LOCK_FD`.
`install-closed.sh` and `install-updater.sh` refuse without an inherited
descriptor; only the updater runs `install-closed.sh` and only `install.sh` runs
`install-updater.sh`. The descriptor reaches a few commands before or during the
lock check: `dirname` and `id -u` in an installer started with it, the identity
check `python3` and `flock` in `acquire_deploy_lock`, and `readlink` in the
`trachuan-deploy` wrapper. After the lock is taken, the three installers close
it for every command except the lock takers, so no package scriptlet, Podman
helper or other long-lived child keeps it open after the install exits.

A busy or unsafe deploy lock never withdraws an election: only a command that
holds the deploy lock withdraws one
([election](ingress-recovery-election.md#selection-digest-and-runtime-files)).

## Holds lock

`hold reconcile` then takes `/run/trachuan-holds.lock`; `ingress-support` and
`elect-ingress` take it only around their file writes. `hold set` and the clears
of other holds take only the short lock, as emergency paths. `hold clear deploy`
takes the deploy lock first, honouring an inherited `TRACHUAN_DEPLOY_LOCK_FD`,
and keeps it throughout its steps, whose order
[ingress reopen](ingress-reopen.md#one-open-function) gives; a busy or unusable
deploy lock fails it at once with
`deploy: hold clear deploy failed: deploy lock busy` (or the lock's reason),
exit 1, and nothing is written. Every wait for `/run/trachuan-holds.lock` is
bounded at 30 seconds, then the command fails as busy without changing anything;
nothing holds that lock across a network call, service command or job. The order
is always deploy lock, then backup lock, then holds lock.

## On busy

`install.sh` exits nonzero, so the updater's interrupted-install path reinstalls
on its next run; an updater run aborts that run and retries on the next timer;
an operator command exits nonzero and the operator reruns it. `ingress-support`
withdraws election and permit under the holds lock before writing changed
projection bytes.
