# Python

Read for the document embedder in `apps/docembed` (ADR 0011); the query embedder is Go. Python under `deploy/` follows [deploy](deploy.md) and [testing](testing.md), not this docembed toolchain. `spikes/` are throwaway.

- uv manages the project: `.python-version` pins the development default, Python 3.14.11; a release build uses the writer pair's Python (`docs/runbooks/embedding-services.md`), `uv.lock` is committed, commands run as `uv run --frozen ...`. Add a dependency with `uv add`, never by editing the lock. The `document` dependency group holds PyTorch; the `dev` group holds pytest and ruff.
- Build backend: to raise the `uv_build` pin, update `requires` and the constraint with its full PyPI hash set in both `apps/docembed` and `apps/agenteval`, then run `uv lock` in each.
- Style: `ruff format` and `ruff check` (rules E, F, I, B, UP, line length 100). Type hints on every public function. One concern per module, at most 400 lines, named after the concern; `__main__.py` only wires startup.
- Tests: pytest under `tests/`, files `test_<subject>.py`, functions `test_<behavior>`. Inject tokenizer, runtime and clock fakes; tests never load the production model, download files or use the network, and never wait on real time beyond 100 ms. A real-model smoke is an opt-in make target the primary runs.
- Never log request bodies, input text or vectors; log code, runtime, counts and latency only. No `trust_remote_code`, no downloads at startup, no environment values in responses.
- Checks: `make docembed-test` (pytest) and `make pre-push` (ruff when uv is installed); CI runs both when `apps/docembed` changes.
