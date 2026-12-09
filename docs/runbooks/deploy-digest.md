# Deploy a new digest

Part of the [host runbook](host.md); the first install is under
[build and install](host.md#build-and-install).

Each line of `images.env` is `NAME_IMAGE=reference@sha256:<64 lowercase hex>`,
in any order, separated by LF only: no carriage returns, quotes, `export` or
spaces around the name. Blank lines and lines starting with `#` are skipped; a
duplicate, unknown or missing required name is refused (`CLOUDFLARED_IMAGE` is
required only with the connector unit). The updater reads `images.env` exactly
as `render-units.sh` does, except that it refuses a file larger than 1 MiB. When
it refuses the file, the reason follows the check's message, for example
`bootstrap images or PostgreSQL unit do not match manifest: duplicate SERVER_IMAGE`
or `held caddy manifest mismatch: images.env is not a readable regular file`.

Check green CI and [image attestations](host.md#build-and-install) on the exact
commit. Keep the old `images.env` outside Git for recovery. Stop all containers,
reload units and restart them to apply mounts, limits and env files. Retain the
data directory and named volumes. Edit `/srv/trachuan/host/images.env`:

```sh
bash /srv/trachuan/host/render-units.sh /srv/trachuan/host/images.env \
  /home/trachuan/.config/containers/systemd /home/trachuan/.config/systemd/user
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
