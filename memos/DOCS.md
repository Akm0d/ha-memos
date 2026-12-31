# Memos for Home Assistant

Open-source, self-hosted note-taking tool built for quick capture.

## Features

- **Instant Capture** — Timeline-first UI. Open, write, done.
- **Markdown Native** — Full Markdown support with preview.
- **Self-hosted** — Your data stays on your Home Assistant.
- **Lightweight** — Minimal resource usage with SQLite storage.
- **Mobile Friendly** — Responsive UI works great on phones.

## Installation

1. Add the repository to Home Assistant and install the Memos add-on.
2. In **Configuration**, optionally set an administrator username and password
   before the first start. You may leave them empty and create an administrator
   inside Memos instead.
3. Start the add-on and select **Open Web UI**. The Memos frontend is embedded
   through Home Assistant ingress and uses **Memos authentication**, not HA SSO.
4. Once authenticated, create Memos access tokens for individual agents.

### Home Assistant Configuration options

| Option | Default | Behavior |
| --- | --- | --- |
| `admin_username` | unset | Optional bootstrap admin; must pair with password |
| `admin_password` | unset | Masked HA option, also stored in HA Supervisor config/backups |
| `admin_password_version` | 1 | Increase to deliberately reset the administrator password |
| `instance_title` | unset | Optional Memos title managed by HA |
| `access_mode` | unmanaged | Select unmanaged, private, or public |
| `allow_registration` | unmanaged | Select unmanaged, allow, or deny |

These map to native Memos 26.10+ declarative configuration, not a custom
database implementation. They apply on startup. **Unmanaged is the default**
because existing Memos installations must not be overwritten automatically.
If you opt in to HA-managed settings, Memos may disable editing those fields
in its own admin UI. The GENERAL setting is a group; the add-on uses native
`ignoreChanges` to leave other documented GENERAL fields editable.

An administrator password is stored by Supervisor in `/data/options.json`;
the generated declarative JSON references a separate temporary password file.
Never share Supervisor options, backups, or secret-bearing logs. Changing the
password text without raising its version does not reset an existing account.
Increasing the version revokes active Memos sessions.

Setting an option back to `unmanaged` explicitly releases the associated
configuration with `destroy: false` so existing data is retained.
A previously provisioned administrator remains a Memos user when released.

### Home Assistant identity (opt-in)

Set `ha_identity: true` in the app Configuration and restart it. Open the
native Memos sidebar. Supervisor supplies the authenticated HA user ID on
each ingress request; the gateway never trusts browser-supplied usernames.

Link your existing Memos account once: in the standalone Memos UI, create a
dedicated personal access token for your own account, then enter the token
in the native ingress account-link page. The gateway validates the token
with Memos before storing it. Each HA user links independently; existing
roles, notes, and permissions remain unchanged. Users without a link
cannot use the Memos API through ingress. HA admin status never grants Memos
admin status.

The linked credential is stored only in the app's private `/data/ha-memos-identities.json`
(mode 0600). HA backups that include app data are sensitive. The browser
does not receive this token from the gateway after linking. Use a dedicated
token and revoke it in Memos to disable the link. Memos' logout menu opens
the HA link management page; unlinking does not revoke the Memos token.
Signing out of HA ends ingress access. Standalone port 5230 keeps independent
Memos authentication for agents and recovery.

Keep a working standalone administrator login before removing an OAuth
provider. Do not disable the provider or delete existing users until
all intended accounts have linked and been tested. HA identity mode
does not enable password authentication or automatically provision accounts.

### Ingress and agent connectivity

The main UI runs under Home Assistant's authenticated ingress path with an
independently built, upstream-version-matched frontend. Home Assistant access
alone does **not** log you into Memos.

The host-mapped TCP `5230` serves the standalone Memos web UI and allows `/api`, `/memos.api*`, `/file`,
`/healthz`, and the native Memos Streamable HTTP MCP endpoint at `/mcp`.
Memos' own authentication and authorization rules apply. Give each external
agent a separate Memos personal access token (PAT), sent as an
`Authorization: Bearer <token>` header for authorized MCP tool calls.
An agent using the mapped port connects to
`http://<home-assistant-host>:5230/mcp`; use HTTPS and appropriate network
access controls for remote browser access. MCP remains independent of Home
Assistant ingress login and does not provide Home Assistant SSO.

Standalone browser pages and assets are available on port `5230`, including
`/auth/callback`, so an external OAuth2/OIDC provider can redirect to a stable
HTTPS URL reverse-proxied to this listener. Home Assistant ingress remains
Supervisor-only and does not automatically share a standalone browser session.

The mapped port now exposes the full Memos web app, not only API/MCP routes.
Restrict host network access appropriately.
The actual Memos process binds only to `127.0.0.1:5231` inside the container.

When running Memos through HA ingress, verify navigation, login, assets,
uploads, and attachments on your system before disabling an old instance.

## Data Storage

All data is stored in the add-on's persistent `/data` directory, including:

- SQLite database
- Uploaded assets

Home Assistant Supervisor retains this directory when the add-on restarts or
updates. Uninstalling the add-on and choosing to remove its data will delete it.

### Upgrading from 0.24.2 or earlier

Those add-on versions could run Memos with its database in the container's
`/var/opt/memos` volume instead of `/data`. Before updating, copy the complete
contents of `/var/opt/memos` from the existing container into its `/data`
directory. Stop Memos while copying so the SQLite database and its WAL files are
consistent. Updating or rebuilding first may make the old container volume
inaccessible.

## Backup

Include the Memos add-on in your Home Assistant backup configuration. Keep at
least one backup on another device or remote backup location.

## Links

- [Memos Documentation](https://usememos.com/docs)
- [Memos GitHub](https://github.com/usememos/memos)
- [Live Demo](https://demo.usememos.com/)

## Maintained Add-on and Release Updates

The maintained add-on repository is https://github.com/Akm0d/ha-memos.
The upstream Memos project is https://github.com/usememos/memos.

A GitHub Actions workflow checks upstream stable releases every six hours,
verifies that the corresponding versioned Docker image exists, and updates
the add-on manifest, Dockerfile, and changelog. The version syntax mirrors
upstream Memos, plus a packaging revision suffix (such as 26.11.0-1).

New releases appear in Home Assistant after its add-on repository refreshes.
Automatic installation requires Home Assistant automatic updates to be enabled.

### Migrating existing Memos installations

If moving an existing Docker-hosted Memos database and attachments:

1. Identify the version running on the old host and back up the entire data
   directory, including SQLite WAL/SHM files when present.
2. Stop the writer and take a consistent backup. Work on a separate copy.
3. Follow the documented upstream upgrade path. Versions 0.22–0.30 need
   a successful run of v0.31.0 before 26.11.0. Versions older than 0.22
   need v0.25.3 and then v0.31.0 first.
4. Install the Home Assistant add-on, stop it before populating the
   add-on's persistent /data directory, and copy the verified migrated data.
5. Start the add-on, inspect logs, and verify memos, users, and attachments.
6. Keep the original host backup and Salt configuration available for
   recovery until the cutover is confirmed.

A Home Assistant add-on backup protects the destination, but does not
substitute for a backup taken before Memos changes its database schema.
See https://usememos.com/docs/operations/upgrade.

## Licensing

The inherited Home Assistant wrapper originated in
https://github.com/nikopolv/ha-addons, which currently has no published
license. New Akm0d-authored release automation is separately covered by
LICENSE-AKM0D.md. This does not relicense third-party files.
