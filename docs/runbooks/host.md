# Run the production host

Sign-up is open: the server unit sets no `SERVER_SIGNUP_EMAILS`, so any verified
Google or mailbox-proven email can create an account. To close sign-up in an
emergency, first create a Podman secret holding a valid, nonempty
comma-separated allowlist (and its Vault secret, if the updater should keep it),
then ship a release whose server unit mounts it as `SERVER_SIGNUP_EMAILS` and
whose bundle tests allow that mount. A missing secret stops the unit, and an
empty or malformed value stops the server.

## Build and install

Run the `Images` workflow on `main`, or use a protected `v*` tag. The primary
checks green CI on the exact commit and its three build attestations, then
selects digest references from the successful workflow summary. Make the GHCR
packages public before anonymous pulls. Keep weights and secrets out of images.
Prepare the [data volume](data-volume.md) before installing: `install.sh`
requires `/srv/trachuan/data` to be mounted. Copy the bundle from the MacBook:

```sh
rsync -a deploy/host/ opc@trachuan-host:/tmp/trachuan-host/
```

On the host, fill the digests in `/tmp/trachuan-host/images.env`; `server.env`
in Git already holds the public `GOOGLE_CLIENT_ID`. Register Google redirect URI
`https://trachuan.vn/api/v1/auth/google/callback`. From the `opc` login:

```sh
sudo bash /tmp/trachuan-host/install.sh /tmp/trachuan-host
```

The installer targets OL9.8 arm64. It uses OL9 BaseOS and AppStream for every
package, plus `ol9_oci_included` for `python39-oci-sdk` only. It requires
SELinux enforcing, cgroup v2 and Podman >= 4.4, and verifies generated units. It
enables lingering and opens 80/443 TCP and 443 UDP. It preserves installed env
files under `/srv/trachuan/host/`; update those files on an existing host. Leave
`SERVER_GOOGLE_ISSUER` and `SERVER_OAUTH_CLIENTS` unset.

The dynamic group `trachuan-host` includes only this instance. Its policy grants
`use metrics` in compartment `trachuan` for namespace `trachuan_host`. The
installer blocks metadata HTTP for `trachuan` and its subordinate UID range,
covering the application and its containers. Other local accounts retain access.
Future Vault grants to the same dynamic group must name the secrets. See
[alarms](alarms.md) for a metadata access check.

The renderer writes literal digests into the user's [Quadlet
directory][quadlet]. All containers use host networking. Only Caddy binds public
addresses on 80/443 TCP and 443 UDP. Go binds `127.0.0.1:8080`, Nitro
`127.0.0.1:3000`, queryembed `127.0.0.1:8091`, PostgreSQL `127.0.0.1:5432`, and
Caddy health `127.0.0.1:8081`. Both trusted-proxy variables are `127.0.0.1/32`.
Go needs outbound HTTPS for Google and arbitrary CIMD hosts, plus SMTP on
port 587. PostgreSQL and queryembed need none. The workflow verifies Nitro's
actual image listener without runtime overrides; `NITRO_HOST` and `NITRO_PORT`
are explicit in the image and env file.

## Provision the model

On the MacBook, set `BUNDLE` to the verified bundle used for the evaluated
corpus. Copy only these serving files, preserving relative paths:

```sh
BUNDLE=work/models/vi_v2-bundle
rsync -aR "$BUNDLE/./bundle.json" "$BUNDLE/./config.json" \
  "$BUNDLE/./tokenizer.json" "$BUNDLE/./tokenizer_config.json" \
  "$BUNDLE/./special_tokens_map.json" "$BUNDLE/./sentencepiece.bpe.model" \
  "$BUNDLE/./onnx/model_int8.onnx" opc@trachuan-host:/tmp/vi_v2-bundle/
```

On the host, before starting queryembed:

```sh
sudo rsync -a --chown=trachuan:trachuan /tmp/vi_v2-bundle/ \
  /srv/trachuan/models/vi_v2-bundle/
sudo find /srv/trachuan/models/vi_v2-bundle -type d -exec chmod 0755 {} +
sudo find /srv/trachuan/models/vi_v2-bundle -type f -exec chmod 0644 {} +
sudo restorecon -RF /srv/trachuan/models
```

Queryembed mounts `/models` read-only with a private SELinux label. Startup
verifies every loaded model and tokenizer file against `bundle.json`. Weights
stay off images; the native libraries are verified against `native.lock` at
build time. Changing the bundle requires a maintenance window with matching
images and corpus. Preserve the bundle's contents and manifest.

## Create secrets

Vault is the source for [secrets](../design/deployment.md#secrets); the updater
installs Podman secrets. The manual block below is owner break-glass only. Use
an interactive Bash terminal with silent reads and keep a recovery copy outside
the host.

```sh
sudo -iu trachuan
export XDG_RUNTIME_DIR=/run/user/$(id -u)
set -euo pipefail
set +x
set +o history
secret() {
  local value
  IFS= read -rs -p "$1: " value </dev/tty; printf '\n' >&2
  [[ -n $value ]] || return 1
  printf '%s' "$value" | podman secret create "$1" - >/dev/null
  unset value
}
db_secret() {
  local name=$1 role=$2 database=$3 url_secret=$4 value
  IFS= read -rs -p "$name: " value </dev/tty; printf '\n' >&2
  [[ -n $value ]] || return 1
  printf '%s' "$value" | podman secret create "$name" - >/dev/null
  printf '%s' "$value" | python3 -c '
import sys, urllib.parse
password = urllib.parse.quote(sys.stdin.read(), safe="")
sys.stdout.write("postgres://" + sys.argv[1] + ":" + password +
                 "@127.0.0.1:5432/" + sys.argv[2] + "?sslmode=disable")
' "$role" "$database" | podman secret create "$url_secret" - >/dev/null
  unset value
}
secret google_client_secret
secret smtp_username
secret smtp_password
openssl rand -base64 32 | tr '+/' '-_' | tr -d '=' | \
  podman secret create account_keys - >/dev/null
secret postgres_password
db_secret auth_db_password auth_owner auth server_auth_database_url
db_secret corpus_reader_password corpus_reader '{database}' server_corpus_database_url
unset -f secret db_secret
```

Use nonempty passwords without newlines. The updater derives the database URL
secrets. No token signing key exists. To rotate a database password, the owner
changes the role with `ALTER ROLE`, then publishes its Vault version. The
updater recreates consumers; initialization secrets do not change existing
roles. Rotate `auth_owner` only with no deployment or activation open, and
publish at once: until the updater reconciles, the host cannot read `auth`, so
deploys and the corpus and frameworks phases fail, the release alarm can fire,
and recovery of an interrupted activation ends `stopped`.

## Account key rotation

Follow [Key ring](../design/accounts.md#key-ring): restart with the new key
first and the old second, run `account keys reseal`, then `account keys check`.
Only after both succeed and the check reports no row on the old key, restart
with the new key alone. Before each restart, as `trachuan` with tracing off,
replace the secret from a private recovery file, one newline-terminated key per
line. Substitute that file's path below. [Replacement][secret-create] needs a
new container; the Quadlet restart recreates the server:

```sh
podman secret create --replace account_keys - </path/to/private/account_keys >/dev/null
systemctl --user restart trachuan-server
```

## First start and database authentication

Continue as `trachuan`. Pull the five pinned images without sourcing the file:

```sh
while IFS='=' read -r key image; do
  case "$key" in *_IMAGE) podman pull "$image" ;; esac
done </srv/trachuan/host/images.env
systemctl --user daemon-reload
systemctl --user start trachuan-postgres
podman exec trachuan-postgres /usr/local/bin/postgres-admin.sh /usr/local/bin/wait-postgres.sh
/srv/trachuan/host/check-postgres-auth.sh
systemctl --user start trachuan-caddy
systemctl --user status trachuan-postgres trachuan-migrate \
  trachuan-queryembed trachuan-server trachuan-web trachuan-caddy
```

Bootstrap waits for the temporary Unix socket; host checks wait for TCP with a
120-second readiness deadline. Initialization requires SCRAM for every TCP and
socket connection. Bootstrap creates `auth`, `auth_owner` and `corpus_reader`
using mounted passwords. The check first proves authenticated access, then
proves that passwordless `postgres` connections to `127.0.0.1:5432` and the
socket fail specifically for lack of a password. Migrations require that check
before `server migrate` runs. All admin commands below use `postgres-admin.sh`,
which reads the mounted password into its environment. Do not substitute
password arguments or trust.

PostgreSQL data lives on the separate data volume. Never remove it to retry
initialization. `/readyz` stays 503 until an active corpus passes its recipe
check; [server-local.md](server-local.md) owns server command behavior.

### Repair an initialized cluster

Init flags do not repair an initialized cluster. Recreate PostgreSQL from its
updated unit for new mounts, retaining data. As `trachuan`, rewrite HBA and
reload with the current host script streamed over stdin; a single-file bind
mount can retain a stale inode. Mounted passwords must match roles. [HBA
reload][hba].

```sh
systemctl --user stop trachuan-caddy trachuan-web trachuan-server trachuan-migrate trachuan-postgres
systemctl --user daemon-reload
systemctl --user start trachuan-postgres
podman exec trachuan-postgres /usr/local/bin/postgres-admin.sh /usr/local/bin/wait-postgres.sh
podman exec -i --user 999:999 trachuan-postgres bash -s \
  </srv/trachuan/host/repair-postgres-auth.sh
/srv/trachuan/host/check-postgres-auth.sh
systemctl --user start trachuan-server trachuan-web
curl --fail http://127.0.0.1:8080/readyz
systemctl --user start trachuan-caddy
```

## Restore and select a corpus release

Follow [release restore](release-restore.md).

## Deploy a new digest

Check green CI for the exact commit and all three attestations. Keep the old
`images.env` outside Git for recovery. Stop all containers, reload units and
start them again so changed mounts, limits and env files take effect. Retain the
data directory and named volumes. Edit `/srv/trachuan/host/images.env`:

```sh
bash /srv/trachuan/host/render-units.sh /srv/trachuan/host/images.env \
  /home/trachuan/.config/containers/systemd
while IFS='=' read -r key image; do
  case "$key" in *_IMAGE) podman pull "$image" ;; esac
done </srv/trachuan/host/images.env
systemctl --user stop trachuan-caddy trachuan-web trachuan-server trachuan-queryembed trachuan-migrate trachuan-postgres
systemctl --user daemon-reload
systemctl --user start trachuan-postgres
podman exec trachuan-postgres /usr/local/bin/postgres-admin.sh /usr/local/bin/wait-postgres.sh
systemctl --user start trachuan-queryembed trachuan-migrate
systemctl --user start trachuan-server trachuan-web
curl --fail http://127.0.0.1:8080/readyz
DB=$(bash /srv/trachuan/host/auth-psql.sh active-db)
```

The restart emptied the buffer cache:
[prewarm](corpus-restore-manual.md#prewarm-a-corpus-database) `$DB`, then start
Caddy:

```sh
systemctl --user start trachuan-caddy
```

Recipe changes also need matching models and corpus while traffic is stopped.
Database version changes need a separate upgrade. Check schema and recipe
compatibility before any rollback; an old digest alone is not a safe rollback.

## Health and logs

```sh
curl --fail http://127.0.0.1:8080/healthz
curl --fail http://127.0.0.1:8080/readyz
curl --fail http://127.0.0.1:8091/healthz
curl --fail http://127.0.0.1:8081/healthz
podman ps --format '{{.Names}} {{.Status}}'
sudo ss -lntup '( sport = :80 or sport = :443 or sport = :3000 or sport = :5432 or sport = :8080 or sport = :8081 or sport = :8091 )'
journalctl --user -u trachuan-server -u trachuan-queryembed -n 100
journalctl --user -u trachuan-postgres -u trachuan-migrate -n 100
```

Confirm Let's Encrypt issued the certificate, `www` preserves the path, and only
Caddy's 80/443 listeners use public addresses. Web uses TCP health on 3000 to
avoid Nitro admission; PostgreSQL uses authenticated `pg_isready`. The edge
preserves Host and Origin. Public `/healthz`, `/readyz` and unrelated
`/.well-known/*` paths must reach web's 404.

## Prove the client address

Access logging is disabled by default. As `opc`, run this proof from the same
IPv4 network as the SSH session. It temporarily enables the snippet, compares
Caddy's peer with the caller, then disables logging and removes the active and
all rotated logs, including compressed files, even when the comparison fails:

```sh
(
  set -euo pipefail
  trap 'sudo -iu trachuan /srv/trachuan/host/client-address-log.sh disable || exit 1' EXIT
  trap 'exit 1' HUP INT TERM
  sudo -iu trachuan /srv/trachuan/host/client-address-log.sh enable
  echo 'From the workstation: curl -4 -sS -o /dev/null https://trachuan.vn/__client-address-check'
  read -r -p 'Press Enter after the request: ' proof_ready </dev/tty
  caller_ip=${SSH_CONNECTION%% *}
  seen_ip=$(sudo -iu trachuan podman exec trachuan-caddy \
    cat /var/log/caddy-proof/client-address-check.json | python3 -c '
import json, sys
rows = [json.loads(line) for line in sys.stdin if line.strip()]
print(rows[-1]["request"]["remote_ip"])
')
  test -n "$caller_ip" && test "$seen_ip" = "$caller_ip"
  echo 'client address proof passed'
)
```

The web catch-all returns 404 for this probe. The snippet and logs live in the
user runtime directory and disappear on reboot. If the shell is killed without
cleanup, run `client-address-log.sh disable` as `trachuan`. Accept traffic only
after the comparison and cleanup succeed. Never copy addresses or logs into Git
or reports.

[quadlet]: https://docs.podman.io/en/latest/markdown/podman-systemd.unit.5.html
[secret-create]:
  https://docs.podman.io/en/v5.8.2/markdown/podman-secret-create.1.html#replace-false
[hba]: https://www.postgresql.org/docs/18/auth-pg-hba-conf.html
