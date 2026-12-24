# Team server

One process hosts the panel and the versioned HTTP API. It serves multiple GitLab
projects on one configured GitLab origin. An instance is addressed by GitLab
project ID. The root manifest supplies its name. Use one deployment per origin.
Local file work needs no database. This is a fresh start. There is no import,
old relay protocol, local message queue, or automatic forwarding via other teams.

## Deploy with Docker Compose

1. Use a private checkout and a recent Docker Compose plugin. Copy
   `.env.example` to `.env` (mode 0600). Generate independent random hex
   strings with `openssl rand -hex 32` for the database password and server key.
   Keep the key separately backed up. Do not regenerate it during upgrades.
2. Set the GitLab HTTPS origin (no path), a service token and the host name.
   Limit that service account to participating projects. It needs project and
   membership API access, clone access, and only where intended, permission to
   push to main and open merge requests. Never use a personal admin token.
3. For local checks use the default loopback binding on port 8434. For local
   Traefik copy `docker-compose.override.example.yml` to `docker-compose.override.yml`.
   For a host with a TLS proxy network named proxy and a resolver named le, copy
   `docker-compose.override.ssl-example.yml` instead. Require HTTPS outside
   loopback. Keep authentication headers, invite fragments and request bodies
   out of access logs. Do not expose PostgreSQL.
4. Run `make up`, then `make health-check`. Migrations run before the service.
   Open the root path in a browser. `make down` retains the two named volumes.
   Keep the same Compose project name on restarts. Never use CI cache storage
   for the database or checkouts. Run only one process per checkout volume.
5. The optional GitLab mirror uses a manual protected-branch job on a dedicated
   training host. Provide protected file variables SSH_PRIVATE_KEY and
   SSH_KNOWN_HOSTS, and SSH_TARGET (user@host). Prepare the checkout at
   ~/vaibe-os-cli on the default branch, .env, TLS override and Docker access.
   The job verifies the revision before calling `make deploy`. It never creates
   credentials. Test on a separate host before relying on this job.

For a native build run `make build`. Apply migrations from migrations/postgres
with golang-migrate to a fresh PostgreSQL database. Export DATABASE_URL,
VAIBE_SERVER_KEY, VAIBE_GITLAB and VAIBE_GITLAB_TOKEN. Run
`bin/vaibe server --data /path/to/private/checkouts`. GET /health checks database
access and the instances table. It does not assert GitLab availability.

## Access and onboarding

Enter a personal GitLab token with read_user in the panel. It is sent as
`Authorization: GitLab <token>` for the current tab and checked with GET /user.
The server uses its own token to check current project membership, including
inherited membership. Maintainers (40+) manage their projects. An active
reporter or above (20+) also needs a specific panel grant or a separately
enrolled device. A panel grant never registers a device. Losing GitLab access
prevents new calls. Explicitly revoke devices and panel access on offboarding,
including before re-adding a member.

Add a canonical HTTPS project URL. Its default branch must be main. Before
issuing invitations, add one internal Member in members/USERNAME/vaibe.yaml
with matching username and one contact like `{channel: gitlab, contact: alice}`.
The directory name need not match the GitLab login. Ambiguous contacts fail.
Enable each direction separately as maintainer of both projects. A removed
route stops new sends, comments and results. History stays with its participants.

GET /v1/panel lists allowed projects and delivery metadata only. Under
/v1/panel/ use JSON POST requests to instances (url), panel (instance, account,
enable), invite (instance, account), revoke (instance, device) and route
(instance, to, enable). IDs are numbers. Give each device its own single-use
link privately. The invite is the fragment, never a query parameter.

## Device protocol

All request bodies are JSON. POST /v1/join takes invite and secret. Generate
a fresh 32-byte random secret in hex and store it outside Git before calling.
Retry with the same secret within 15 minutes if the response is lost. Subsequent
requests use `Authorization: Bearer <secret>`. The server stores token digests.
Each device belongs to one member in one instance. All enrolled members of
either instance can read that conversation. Do not send personal-only content.
The database stores encrypted message text and reasons (AES-256-GCM).
The service holds the key. This is not end-to-end encryption.

GET /v1/messages returns both directions in ID order, with text. It never
marks anything read. Each entry has sent and delivered timestamps, equal
because a commit makes the entry available immediately. The read timestamp is
the first explicit read by the receiving instance. Decisions and results are
separate. Clients should retain processed IDs and inspect new comments.

GET /v1/messages/pending selects inbound undecided requests, unread results
and unread comments before decrypting their text. On open threads a read
comment remains outstanding until a later outgoing comment on the same thread.
This is a queue heuristic. Track unresolved points in the task and consult
full history when reconciling changes.

Use `vaibe message inbox --pending` for routine checks. The unfiltered
`vaibe message inbox` returns the complete history. Files and stdin preserve
UTF-8 including their final line endings. Maintainers can run
`vaibe message publish 101` for a prepared incoming branch or
`vaibe message link --path projects/Reports/tasks/001-first/vaibe.yaml --revision FULL_SHA --source fixes --issue FIX-1`
after verifying the target and current main commit.

For each mutation below persist an Idempotency-Key UUID before sending.
Reuse the same UUID and body for the same operation across a member's devices.
The server returns an id. A changed request under the same key conflicts.

| POST path | JSON fields | Result |
| --- | --- | --- |
| /v1/messages | to, text | New message ID |
| /v1/messages/ID/comment | text | New comment ID with parent, addressed to the other side |
| /v1/messages/ID/read | {} | That entry only |
| /v1/messages/ID/decide | decision (accepted or rejected), text (reason) | First decision on an incoming root wins |
| /v1/messages/ID/reply | text | New result with reply-to |
| /v1/messages/ID/publish | {} | Maintainer only. Draft MR IID for an existing vaibe/message-ID branch in the receiving project. No message content is published |
| /v1/link | path, revision, source, issue | Maintainer only. Project ID after adding one external_links entry to an active task |

For a link supply the full main revision and a tracked path such as
projects/Reports/tasks/001-first/vaibe.yaml. The project directory, local ID
and manifest must agree. On rename or archive, resolve the task again.
A dirty, divergent or stale checkout blocks the edit. The service fast-forwards
before editing and never force-pushes. It neither mirrors tracker text nor
commits just to store a tracker hash.

400 means invalid input, 403 means denied, 409 requires reconciliation and
503 signals unavailability or an uncertain result. Never infer success from a
timeout. The publishing journal reserves one attempt per incoming message.
A retry searches all MR states for the same branch pair, including closed MRs.
If no result can be established, inspect GitLab before intervening. The server
does not blindly issue another POST.

## Recovery

Run `make db-backup` before an upgrade and periodically. Protect the dump as
sensitive data. Move encrypted backups off host, with separate access to the
original key. A dump covers committed rows up to its snapshot only. Preserve
Git independently and keep device secrets in the clients' protected storage.

1. Stop writers. Restore to an isolated fresh database for the same release
   using `pg_restore --exit-on-error -d "$DATABASE_URL" backup.dump`. Keep the
   original GitLab origin, project IDs and encryption key. Do not connect
   restored state to unrelated repositories.
2. Run the native server with --recovery on loopback. It rejects all writes.
   Verify the panel and authenticated history. Compare devices and revocations
   with the live roster before restoring client access. Invalidate lost devices.
3. Inspect unfinished operations (null result), publications (null iid), Git
   branches and MR history. Reconcile any post-snapshot changes externally.
   Never resend automatically. Preserve dirty copies separately. A clean
   checkout is rebuilt from Git at registration or the next required refresh.
4. Resume normal mode only after reconciliation. Test one reply and verify the
   original discussion. If a device secret is lost, revoke that device and
   issue a new invitation. Other devices remain registered.

Run `make test-server` with Docker for disposable PostgreSQL, local repositories,
HTTP API tests and a dump/restore exercise. These tests substitute the GitLab
service. Verify the hosting permissions and SSH delivery on the target separately.

For the optional browser pass set VAIBE_TEST_BROWSER=1, make playwright-core
available to Node, and set CHROMIUM_PATH to a local Chromium executable.
VAIBE_SCREENSHOTS may point to a private, existing output directory.
