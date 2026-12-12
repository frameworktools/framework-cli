---
id: configuration
title: Servers, tokens, and environment variables
description: Server resolution order, keyring token storage, and environment variables
section: guides
position: 4
---

`fw` shares server configuration and keyring credentials with the R and Python Framework packages. Signing in once with `fw login`, `framework::cloud_login()`, or `framework-py` authenticates all three tools on the machine.

## Server resolution

Account-scoped commands (`fw status`, `fw logout`, `fw projects list`, `fw blueprints list`, `fw new`) select the Framework Cloud server in this order:

1. `--url` flag
2. `FW_CLOUD_URL` environment variable
3. Last server saved by `fw login`, `framework::cloud_login()`, or `framework-py`

When using a project token from a project’s `.env`, project-scoped commands (`fw publish`, `fw project push-spec`, `fw project status`, `fw pull`, `fw push`, `fw data pull`, `fw data push`, `fw skills pull`) use this order, so each project stays bound to the server that issued its token:

1. `--url` flag
2. `FW_CLOUD_URL` in the project's `.env`
3. `FW_CLOUD_URL` environment variable
4. Saved login server, only for a project without `FW_PROJECT_TOKEN`. When saved logins name different servers, the command fails and asks for `FW_CLOUD_URL` in `.env`.

A project token never falls back to a saved login. If you export `FW_PROJECT_TOKEN`, export `FW_CLOUD_URL` alongside it. When the project file and environment name different servers, the command stops before sending the token. Unset the exported token to use the project link, or pass `--url` on commands that support an explicit override.

With none of these set, commands exit with an error. They never fall back to `https://framework.pub`. `fw login` without `--url`, `FW_CLOUD_URL`, or a saved login names `https://framework.pub` and asks before connecting.

Plain `http://` URLs are permitted only for `localhost` and loopback addresses.

## Token storage

`fw login` stores personal API tokens in the OS keyring (macOS Keychain, Windows Credential Manager, or Linux Secret Service) under service `framework-cloud:<host>` and account `token`. On headless Linux hosts and HPC clusters without a keyring daemon, `fw` writes a `0600` token file inside its configuration directory instead.

`fw config path` prints both `fw`'s configuration directory and the R package's configuration directory. `fw config sync` copies saved `cloud.yml` and fallback token files from the R directory into `fw`'s directory without overwriting existing files (keyring entries are already shared directly).

## Environment variables

| Variable | Purpose |
|---|---|
| `FW_CLOUD_URL` | Default Framework Cloud server URL when `--url` is omitted |
| `FW_CLOUD_TOKEN` | Personal API token overriding stored keyring or file tokens. Sent only to the server `--url`, `FW_CLOUD_URL`, or your last login names |
| `FW_TOKEN_FILE` | Path to a file containing the API token (disables keyring lookup when set) |
| `FW_CONFIG_HOME` | Configuration directory for `fw` (default `~/.config/framework`) |
| `FW_RSCRIPT` | Path to the `Rscript` executable |
| `FW_UV` | Path to the `uv` executable |
| `FW_PYTHON` | Path to a Python executable, used instead of `uv` when set |
| `FW_PYTHON_PACKAGE` | Package spec or local path passed to `uv` for `framework-py` |

Keyring entries are scoped per server host. `FW_CLOUD_TOKEN` and `FW_TOKEN_FILE` name no server, so `fw` sends them only to the server your own settings name: `--url`, `FW_CLOUD_URL` in the environment, or your last login. A server named only by a project's files, such as its `.env` or skills lock, never gets them. Set `FW_CLOUD_URL` with `FW_CLOUD_TOKEN`.

Project `.env` files store `FW_PROJECT_TOKEN` and `FW_CLOUD_URL`, written by `fw new`, `fw adopt --cloud`, or `fw project link`. `FW_CLOUD_URL` is always the server that issued the token; a different value is replaced. Other lines are kept. `fw` refuses to write a token into a `.env` file tracked by Git or a symbolic link.

> [!TIP]
> In CI pipelines, pass `FW_CLOUD_TOKEN` (for account commands) from your CI secret store, and write `FW_PROJECT_TOKEN` (for project commands) to the project's `.env`, rather than running `fw login`. A CI runner has no saved login, so set `FW_CLOUD_URL` too, such as `FW_CLOUD_URL=https://framework.pub`. Without it, or `--url`, `fw` stops with "no Framework Cloud server is chosen" and sends the token nowhere.
