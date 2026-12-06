# Check the home sample

With `SERVER_PUBLIC_SAMPLE=true`, the server computes the home sample once per
activation ([public home sample](../design/web-home-sample.md)). After an
activation or rollback, check that
`curl -sS https://trachuan.vn/api/v1/public/sample` returns 200 with the active
release (`corpus_status` names it) and an `X-Sample-Status-Date` header, and
that the home page shows that release. A 503 leaves the stored sample on the
page, labelled as stored; investigate it from the server's sample log line
without blocking or repeating the activation.

While the flag is off, or to renew the stored fallback, refresh it from the
MacBook with a personal token, typed at a hidden prompt rather than on the
command line:

```sh
read -rs TRACHUAN_TOKEN && export TRACHUAN_TOKEN
TRACHUAN_URL=https://trachuan.vn node apps/web/scripts/make-sample.mjs
unset TRACHUAN_TOKEN
```

The script rewrites `apps/web/app/data/sample-result.json` and
`sample-result.meta.json`. Review the diff and open a web pull request with both
files; the sample reaches the site with the next tag.
