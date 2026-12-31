# Developing Pairfob

This page holds the contributor and maintainer detail that used to live in the
README: running the stack locally, testing on a real phone, verification, and
releases. Agent-facing rules live in [`AGENTS.md`](../AGENTS.md).

## Local stack

Install PWA dependencies once:

```sh
(cd pwa && bun install --frozen-lockfile)
```

Build and run the daemon from this checkout as shown in the README quick
start; it serves the PWA itself. `PAIRFOB_DEV_FAKE_RUNTIME=1` gives built-in
demo data and `PAIRFOB_HERDR_AUTOSTART=0` skips starting Herdr.

`PAIRFOB_HEALTH_ADDR=127.0.0.1:<port>` opens an extra listener that serves only
`GET /v2/health`; it is loopback-only and off by default.

`PAIRFOB_CLAUDE_ROOTS` and `PAIRFOB_CODEX_ROOTS` each hold absolute, existing
directories separated by the OS list separator (`:` on Unix); the daemon
searches them for agent transcripts besides its own. The default root
(`CLAUDE_CONFIG_DIR` or `~/.claude`; `CODEX_HOME` or `~/.codex`) is searched
first, then the listed roots in the order written, and the first root that
holds the session id wins. Every root gets the same symlink and containment
checks.

Phone uploads (screenshots) are stored under
`<upload dir>/<16 hex root hash>/<uuid>/`. The upload dir is
`$PAIRFOB_UPLOAD_DIR` (must be an absolute path; the daemon refuses to start
otherwise) and defaults to `os.TempDir()/pairfob-attachments`. It may name a
dedicated directory under `/tmp`, such as `/tmp/pairfob-uploads`, so that other
sandboxed windows of the same user can read the uploads.

The daemon checks the upload dir at startup, before each upload and before each
cleanup:

- The upload dir itself must be a real directory, not a symlink, owned by the
  daemon's user. Its parents are not checked (on macOS `/tmp` is a symlink).
- A missing upload dir is created with mode 0700 (an unset default only on the
  first upload). One that is open to group or others is restricted to 0700.
- The `<hash>` and `<uuid>` directories must not be symlinks.

A dir that fails the check does not stop the daemon: the startup log names it
and the reason, uploads are refused and nothing is deleted until it is fixed
(no restart needed).

The daemon deletes upload directories last modified more than 24 hours ago at
startup and then every hour; uploads still in progress are kept. Only real
directories named like uploads (16 hex, then 32 hex) are deleted; other files,
directories and symlinks are left alone. When `PAIRFOB_UPLOAD_DIR` is set, the
old default directory is also cleaned the same way (not moved). Voice
recordings are still deleted right after transcription, and one that is no
longer a regular file is not sent.

Claude history and trace (`internal/journal/claude_user.go`) show a
`queued_command` attachment of `origin.kind` `human` with `humanTurn` true as a
user message, since a prompt typed while the session is busy is stored there.
They hide `user` entries with `isMeta` or a non-human `origin.kind`, and user
text starting with `<task-notification>`, `<cross-session-message`,
`<system-reminder>` or `<local-command-`. History shows a queued prompt and a
user entry of the same text less than a minute apart once; trace does not
pair them, and a pair split by a history page boundary shows twice.

## Verification

Choose checks by change scope and stage; the full rules are in
[`AGENTS.md#verify`](../AGENTS.md#verify). In short:

- During local iteration, run affected module tests and relevant type/format
  checks. Include affected consumers when shared code changes.
- For UI behavior/layout changes, check the changed interactions and viewports
  in a browser. Documentation/copy-only changes need relevant diff, link or
  rendering checks, not unrelated code suites.
- Before delivering backend, protocol, cross-module contract or release-tooling
  changes, run `./scripts/verify.sh` once on the final candidate. This includes
  gofmt, vet, Go tests (including race), vulnerability checks, PWA tests, typechecks and production builds. Regenerate changed protocol
  vectors with `go run ./cmd/genvectors` first. In `verify-go.sh`, a govulncheck
  finding or failure only warns on a pull request that leaves `go.mod`, `go.sum`
  and `mise.toml` unchanged; it blocks other pull requests, main and local runs.
- Reuse passed checks while their inputs, dependencies, configuration and
  relevant environment remain unchanged. Rerun checks affected by later edits;
  a new commit or status request alone does not require another full run.

`scripts/build-release.sh` builds `bin/pairfob` with the embedded phone app from a clean checkout; it needs network, Go and bun on the PATH. The daemon runs in the foreground, under any supervisor, when `pairfob` is started with no arguments.

## Protocol invariants

Envelope bytes stay `pairfob.v1` (`proto/envelope.md`, `proto/rpc.schema.json`,
`proto/pairfob-vectors.json`). Mux control is `pairfob.v2`
(`proto/envelope-v2.md`). HKDF info, AAD, Argon2id, DeviceHello and inner RPC
fields are frozen; `pair_loc` never enters SPAKE / Argon2. There is no `/v1/ws`
origin.

`GetConfig.capabilities` is a closed object (eleven required keys plus optional
ones such as `rename_file`, `delete_file` and `upload_file_v2`) and is the only
authority for which operations the phone shows. Mutations carry a fresh
`operation_id` and are never retried automatically; `unknown_outcome`
refreshes, it does not replay. Paths and cwd fail closed outside live snapshot
roots or `PAIRFOB_ALLOWED_ROOTS`.

## Releases

Cross-compile downloadable binaries with `./scripts/release.sh` (SemVer from
`git tag vX.Y.Z`).

## Tracing

Set `PAIRFOB_OTLP_TRACES_ENDPOINT` to a full OTLP/HTTP URL (protobuf), for
example `http://127.0.0.1:10428/insert/opentelemetry/v1/traces` for the local
VictoriaTraces. Unset or empty disables export completely.

Each
`TranscribeAudio` call yields `voice.transcribe` with children `phone.record`,
`phone.upload` (from the phone's `client_timing`) and `typeless.request`; the
`request.id` attribute equals the `X-Request-Id` sent to typeless. Spans carry
no transcript, path, device id or URL. Browse them at
`http://127.0.0.1:10428/select/vmui` filtered by `service=pairfob`.

Each `TerminalOpen` with valid parameters yields `terminal.open` with one child
per stage reached: `find_pane`, `spawn`, `first_frame`, `register`, `reply`. A
failure marks the root and the last child as errors, with `error.kind` set to the
reason and `exit_code` when the Herdr program exited. Spans carry no pane id,
path, terminal text, stderr or URL.

A failed open also writes one daemon log line, with or without an endpoint, at
most once per pane and reason in 10 seconds:

```
pairfob: terminal open failed rpc=TerminalOpen pane=w0:p1 stage=first_frame reason=server_connection exit=1 elapsed_ms=40 herdr=0.9.5
```

`exit` is `none` when there is no exit code. `herdr` comes from the program's
`--version`, asked after the failure, and is `unknown` unless the output is
`herdr N.N.N`.

| reason | meaning |
| --- | --- |
| `binary_missing` | the Herdr program was not found |
| `not_executable` | the Herdr program cannot be executed |
| `spawn` | the program could not be started for another cause |
| `timeout` | no first frame (or no pane list) in time |
| `server_connection` | Herdr lost or could not reach its server |
| `pane_missing` | the pane no longer exists |
| `already_attached` | the terminal is already controlled |
| `bad_record` | the program sent a record pairfob cannot read |
| `closed_record` | the program reported the terminal closed |
| `exited` | the program exited without a first frame, cause not recognised |
| `other` | anything else |
