# Changelog

## 0.8.11

- When exporting `FW_PROJECT_TOKEN`, set `FW_CLOUD_URL` alongside it or use an explicit `--url`. A conflicting project server stops the request. Linking refuses symbolic links and replaces the project’s `.env` without modifying hard-linked files.
- GitHub Pages publishing checks the push destination, commits only generated changes, and verifies delivery on unchanged retries. HTML reports include only the referenced sibling resource folders.
- Static publishing protects local edits, source files, and prior versions. Republishing an intact archive restores missing latest files. S3 publishing uses a temporary lock per prefix and requires conditional object creation and deletion permissions.
- Stata pulls apply the reviewed skills plan, preserve custom instructions, reject unsupported catalog YAML, and report rejected project tokens with exit code 3. Upgrades select the nearest legacy project.
- Project downloads reject oversized responses and ZIP entries before installing partial files.

## 0.8.10

- Security: `FW_CLOUD_TOKEN` and `FW_TOKEN_FILE` go only to the server the user scope names: `--url`, `FW_CLOUD_URL` in the environment, or the saved login. A server named in a project's `.env`, layers, or `.framework/skills.lock.json` no longer gets them. A server URL from the lock or layers that isn't a valid server URL, such as plain http to a remote host, gets no token at all.
- CI: a runner with `FW_CLOUD_TOKEN` and no saved login now needs `FW_CLOUD_URL` (or `--url`), such as `FW_CLOUD_URL=https://framework.pub`. Without it, fw stops with "no Framework Cloud server is chosen" and sends the token nowhere.
- Security: specs and layers refuse a path into `.git`, in any letter case and with the trailing dots and spaces Windows drops, in `directories`, `render_dirs`, `extra_directories`, `files`, skill files, and data paths. The schemas are synced from framework 2.1.10.
- Security: `fw new` for Stata refuses a layer file inside `.git` (any letter case), and its git commands run with no fsmonitor command and no hooks.
- Security: `fw new --github` clones only an `https://github.com/OWNER/REPO` URL, and passes it after `--`.
- Publishing leaves out secrets and metadata: `.git`, `.framework`, `.env` and `.env.*`, `.Renviron`, `.Rhistory`, `.netrc`, `.npmrc`, `.pypirc`, `.ssh`, `.aws`, `.gnupg`, SSH private keys, and `*.pem`, `*.key`, `*.p12`, and `*.pfx` files. A folder destination inside the folder being published is refused.
- A path through a symbolic link into a folder named private needs `--include-private`, as the folder's own path does.
- Folder publishing replaces `<slug>/` only when it is empty or holds an earlier artifact, and writes the site's `index.html` and `index.json` only when fw wrote them.
- Republishing unchanged files to a folder, S3, or GitHub keeps the version. The generated page no longer holds the build time.
- S3 publishing removes files the new version doesn't have from the unversioned copy. The `v/` archives are kept.
- Publishing a folder to Framework Cloud no longer applies the static bundle's rules: a top-level `v/` or `artifact.json` is allowed. `--entrypoint ./index.html` works for every destination.
- Linking a project writes `.env` with mode 0600, even when it existed with another mode, and checks that git doesn't track `.env` before asking for a pull token.
- `fw data pull` refuses, with a warning, registry entries that fail the catalog's checks or are named as a group of other entries or inside one. `--json` lists them under `entries.refused`.
- A local skill scan skips files an operating system leaves in folders, as R's does: `.DS_Store`, `Thumbs.db`, `ehthumbs.db`, `desktop.ini`, and `Icon\r` in any letter case, and names starting with `._`, at every depth. A folder so named is skipped whole. They no longer mark a skill edited. Bundles from Framework Cloud hash as sent.

## 0.8.9

- New: `fw artifacts flatten SLUG` keeps only an artifact's newest version, as version 1, and deletes the older versions for good. It asks first, defaulting to No, and needs `--yes` without a terminal. Inside a linked project it uses the project token; `--project` uses your login. Needs a Framework Cloud server with the flatten API.
- Static reader: a table's Download CSV (or TSV) gets the whole table, the published file when the page shows part of it.

## 0.8.7

- New: project structure artifacts. `fw project structure [PATH...]` prints the folder tree, with each ignored file's rule, and uploads nothing. `fw publish --structure [PATH...]` publishes the tree to Framework Cloud as a `tree` artifact, with `--depth`, `--exclude`, `--note PATH=TEXT`, `--open`, `--highlight`, and `--ignored rules|hide`. Ignored files publish as one row per rule with a file count, and ignored, private, and too-deep folders as a file count, so their names never upload. git decides what is ignored; without git, fw reads the root `.gitignore`. The R, Python, and Stata packages build the same tree.
- `fw publish --kind tree` publishes a tree document written by another client, and `--display` takes `notes` and `ignored`.

## 0.8.0

- Skills lock v2. `.framework/skills.lock.json` tracks each skill by its identity (a built-in, a Cloud skill, setup text, or a folder not yet pushed) and records the last synced hash of each copy. fw reads a schema 1 lock and writes schema 2 only when a command changes the lock. A lock from a newer client stops skill commands with `lock_schema_unsupported` and the advice to update fw.
- `fw skills pull`, `fw skills push`, `fw skills copy`, and the skill parts of `fw pull` and `fw push` run one planner, shared with the R and Python packages and checked against 63 shared scenarios. Changes in behavior:
  - A copy reverted to an older version counts as edited and is kept.
  - A copy missing next to unedited copies is restored. Next to an edited copy, the skill is diverged.
  - A new assistant folder gets the setup's copy when the other copies are unedited.
  - Offline, every tracked skill the package doesn't ship, your own Cloud skills included, is reported unavailable.
  - Setup text (inline skills) is recorded in the lock.
  - A skill whose copies are all gone is restored from Framework Cloud at its newest version when you are signed in.
  - After a folder rename, pull and push name `fw skills move` instead of `fw skills sync --id`. `fw skills sync --id` no longer moves an entry.
  - Push recognizes a tracked copy moved or renamed by hand, by its name or its recorded bytes, even when the skill's other copies are still there, and names `fw skills move` on both rows. With more than one match it names no command. Only a folder with no match gets the `fw skills sync` hint.
  - A copy tracked as another skill, or another variant, is kept with the `fw skills move --id` command that switches it.
- Rare states stop before writing anything, with an error code: `lock_migrate_conflict` (two v1 entries for one skill at different versions), `paths_alias` (two setup names that are one folder on a case-insensitive volume), `copy_source_missing`, `copy_source_unreadable`, `copy_target_unreadable`, and `move_target_owned` (a move onto any path the lock tracks).
- A push of a skill whose first push stopped before Framework Cloud replied is refused with `first_push_pending` until `--force`.
- A rollback never deletes a copy it wrote. It moves the copy to `.framework/skills-backups/` and names it in the error.
- New: `fw skills move FROM [TO]` moves tracked copies to another folder, or records a move made by hand, and `--id`, `--builtin`, and `--variant` switch which skill a copy tracks.
- `fw skills push` sends nothing for a skill whose edited bytes Cloud already has: the row is `current`, and the lock records Cloud's version.
- Cloud skills' known hashes include the setup's `sync.known_hashes` and a snapshot's `known_hashes`, when Cloud sends them.
- `--json` rows add `reason_code`, `hint_key`, and `hint_args`. `fw skills push --json` rows list `paths` instead of `path`.
- Built-in Stata skills ship `internal/stata/skill-history.json`, the hash of every version fw has shipped, so an older unedited copy is recognized.
- Commands that write the lock (`fw skills copy`, `fw skills move`, `fw skills sync`, and `fw skills push`) first check that the project's language package reads lock v2: framework 2.1.0 or later in R projects, framework-py 0.1.0.dev31 or later in Python projects, found by their `skills_copy()` and `skills_move()`. Dry runs aren't checked.
- `fw skills push` fails a Cloud skill tracked on another server, before asking or writing anything, and stops with `lock_changed` when the lock changed while it asked to continue.
- A setup skill whose bundle doesn't hash to its `sync.hash` stops the pull before anything is installed.
- A move that fails partway moves back the folders it already moved, and names any it couldn't.
- Case-only name differences are one folder only on a case-insensitive volume, so Linux projects never see a false `paths_alias`.
