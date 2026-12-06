# Inter-instance networking

Networking is opt-in. The first release is designed for managed LANs and VPNs.
An instance can exchange messages with multiple peers. Each peer has an
explicit route. Instances keep their own workspaces and share selected message
payloads.

## Pair two instances directly

On Alice, choose an address Bob can reach. On the same computer, give each
instance a different loopback port.

```sh
vaibe network start --listen 127.0.0.1:18433
vaibe network invite
```

Send the printed invitation to Bob privately. In Bob's instance:

```sh
vaibe network start --listen 127.0.0.1:18434
vaibe network join 'VAIBE_INVITATION_LINK'
```

The first network command initializes each instance. `vaibe network peers`
shows the paired instance on both sides. A link expires after 15 minutes and
can enroll one peer, which can retry the same enrollment until expiration.

On different hosts, use reachable LAN or VPN addresses. When an instance
binds to a wildcard address or advertises a different origin, pass its
reachable HTTPS origin to `network invite --endpoint` or
`network join --endpoint`. Both instances save each other's trust data in
their local network state during pairing.

## Connect instances through a relay

Keep a managed relay in its own directory or Git repository. Run these commands
from the relay checkout:

```sh
vaibe relay init
vaibe relay office add team
vaibe relay start
vaibe relay status
vaibe relay invite --office team
```

Create one invitation per instance and share each link privately. Use
`relay init --listen <host:port> --endpoint <https-origin>` for a relay
reachable over a LAN or VPN. In each instance:

```sh
vaibe network join 'VAIBE_INVITATION_LINK'
vaibe network start
vaibe network peers
```

Use a different `network start --listen <host:port>` for each instance on the
same host. A running instance listens for direct connections while it
synchronizes with the relay. The relay publishes the allowed peers on join
and during synchronization. Previously pinned message keys stay pinned.
Existing direct pairings and relay enrollment can coexist. An explicit direct
pairing uses its direct route. A saved relay preference from an older
configuration is preserved.

### Deploy a relay from Git

`vaibe relay init` writes a root `vaibe.yaml` with the relay's public ID and
addresses. Commit that file and the generated `.gitignore` to the relay
repository.

```yaml
schema:
  kind: Relay
  version: 1.0
id: 613119d0-0012-4cbc-a3e0-c90151790406
listen: 0.0.0.0:8434
endpoint: https://relay.example:8434
```

In the deployed checkout, run `vaibe relay serve` for a foreground process
managed by a service supervisor, or use `vaibe relay start` to run it in the
background. A fresh checkout can start directly from its manifest. The relay
creates local TLS files on first start when using its built-in TLS.

The default runtime directory is `.vaibe/var/relay/`. It holds TLS files,
the SQLite database with office membership, invitations and queued messages,
and process files and logs. Preserve this directory across deploys. A CI
deployment that replaces the checkout can use a separate persistent directory:

```sh
vaibe relay stop --state-dir /srv/vaibe/relay-state
vaibe relay start --state-dir /srv/vaibe/relay-state
```

Use the same state path for relay administration commands. Existing instances
pin the relay certificate, so restore its TLS files together with the database.
To change the configured addresses, edit `vaibe.yaml` and restart the relay.

For an older relay, run `vaibe relay init` from its existing workspace. Pass its
original `--state-dir` if it used a custom one. This exports the existing ID and
addresses into the root manifest and preserves the TLS files and database.
Relays already using `.vaibe-relay/` continue using that directory.

### Deploy with Docker Compose

The server needs Docker Compose and access to the public
`ghcr.io/vaibe-os/vaibe` image. Use a release that supports the root `Relay`
manifest or the `main` image.

1. Prepare the relay's `vaibe.yaml` on a machine with that CLI. Run this for a
   new relay, using an HTTPS address reachable from the instances' LAN or VPN.

   ```sh
   vaibe relay init --listen 0.0.0.0:8434 --endpoint https://relay.example:8434
   ```

   For an existing relay, follow the migration above and update `listen` in
   the manifest to `0.0.0.0:8434` for the container. Commit `vaibe.yaml` and
   `.gitignore` to the relay repository and check it out on the server.

2. Create `compose.yaml` beside `vaibe.yaml` in the relay checkout. To pin
   the container version for CI, use a release tag in `image`.

   ```yaml
   services:
     relay:
       image: ghcr.io/vaibe-os/vaibe:main
       command: ["relay", "serve", "--state-dir", "/state"]
       ports:
         - "8434:8434"
       volumes:
         - type: bind
           source: ./vaibe.yaml
           target: /workspace/vaibe.yaml
           read_only: true
           bind:
             create_host_path: false
         - type: bind
           source: ${VAIBE_RELAY_STATE_DIR:-/srv/vaibe/relay-state}
           target: /state
           bind:
             create_host_path: false
       restart: unless-stopped
   ```

3. For a fresh deployment, create the state directory and start the relay.

   ```sh
   sudo install -d -m 0700 /srv/vaibe/relay-state
   docker compose up -d --pull always relay
   docker compose exec relay vaibe relay status --state-dir /state
   ```

   For an existing relay, stop the old process and set
   `VAIBE_RELAY_STATE_DIR` in the Compose `.env` file to its absolute state
   directory on the Docker host. Start Compose with that directory mounted so
   the TLS identity, office membership, and queued messages are preserved.

   Publish the relay's TCP port on a network the instances can reach. For
   example, use `"443:8434"` when the endpoint uses port 443 on the Docker
   host. If a load balancer sits in front of the relay, use TCP passthrough
   so the relay can authenticate client certificates.

4. Manage offices and issue invitations through the running container.

   ```sh
   docker compose exec relay vaibe relay office add --state-dir /state team
   docker compose exec relay vaibe relay invite --office team --state-dir /state
   docker compose logs --tail=100 relay
   ```

   After updating the relay manifest or image tag, run
   `docker compose up -d --pull always --force-recreate relay`. Keep the same state
   directory across deployments.

### Overlapping offices

Instances can exchange messages through a relay when they share an office.
An instance can join multiple offices using separate invitation links. For
example, enroll A, B and C in `abc`, A and D in `ad`, and D and C in `dc`.
D can exchange messages with A and C. B and D share no relay route.

`vaibe relay office list` shows office names and member counts.
`vaibe relay office remove <name>` removes its membership and invalidates
its invitations. Members keep access through other offices they still share.
Mail queued on a route that is no longer allowed stays inaccessible while
that route is closed.

On a relay that has never used offices, `vaibe relay invite` enrolls instances
in one shared space. Adding the first office switches the relay to
office-based access. Removing the last office leaves relay access closed
until an office is added and instances are enrolled in it.

## Network state and upgrades

The tracked `vaibe.yaml` contains the instance ID and declarations for the
relay and explicitly configured peers. Public message keys, trust pins,
private identity material, TLS files and listen settings are kept in the
ignored `.vaibe/var/network/` directory. Back up that directory and the
relay's state directory so you can restore identities and queued messages.

When upgrading, stop any older network and mailbox processes and the relay
before restarting them with the updated CLI. The new CLI migrates existing
network fields and local JSON configuration to YAML. On a shared instance,
commit the sanitized `vaibe.yaml` from the server checkout and pull it into
member clones. Keep each clone's local device state. Links issued before
the upgrade can still be used until they expire.

For direct and hybrid deployments, `vaibe network start` starts the direct
listener and periodic message synchronization. Use `network stop` to stop
the background process. Logs are in `.vaibe/var/network/network.log`.
`vaibe network serve` runs the direct listener on its own. The default
address is `127.0.0.1:8433`. Use `vaibe message sync` for one exchange pass or
`vaibe message sync --watch` to keep synchronizing in the foreground.

### Manual CA-based setup

Use `--tls-cert`, `--tls-key` and `--tls-ca` or their matching
`VAIBE_TLS_CERT`, `VAIBE_TLS_KEY` and `VAIBE_TLS_CA` environment variables
to supply custom TLS material. Instance certificates need a URI SAN of
`urn:vaibe:instance:<uuid>` and client authentication usage. A server
certificate needs server authentication usage and a SAN matching its URL
when clients use ordinary CA-based verification.

A manual CA-based relay takes a separate state directory and a local YAML
file mapping member UUIDs to Ed25519 public keys. Run
`vaibe relay serve --config relay-members.yaml --state-dir <dir>` with the TLS
options above. Declare each peer by ID in `vaibe.yaml` and store local
`relay_url` and peer trust data in
`.vaibe/var/network/settings.yaml` with `schema: {kind: NetworkSettings,
version: 1.0}`, the instance `id`, and `via_relay: true` on each relay peer.
Use the same local `peers` mapping for manual direct connections with
`signing_key`, `encryption_key`, and an `endpoint` for each peer. Both
participants need the other's public keys. Use invitations for managed
relays and direct pairings.

## Share a team mailbox across Git clones

Use a dedicated server checkout for the team instance. It runs one network
identity through an up-to-date relay and a separate HTTPS mailbox API
for team members. Commit the team `vaibe.yaml` so clones have the same
`network.id` and dependencies. Keep the network state and device credentials
under the ignored `.vaibe/var/network/` directory. Back up the entire server
network directory, including `messages.db` and the team API TLS files. Mount
the same persistent storage for both server processes.

In the server checkout, initialize networking and join the existing
relay if the team has yet to join. Then enable the mailbox API:

```sh
vaibe network start
vaibe team init --listen 192.0.2.10:8435 --endpoint https://192.0.2.10:8435
vaibe team start
```

Replace the example address with the server's reachable LAN or VPN address.
For a local test, use `vaibe team init` with its loopback default.
Use `vaibe team stop` to stop the mailbox API, or `vaibe team serve` to run
it in the foreground. Keep the network process and the mailbox API running
for delivery and review.

From the server checkout, run `vaibe team invite "Alice"` and repeat
with each member's name. Share each single-use link over a trusted channel
within 15 minutes. In a clone of the team repository:

```sh
vaibe package install
vaibe team join 'TEAM_INVITATION_LINK'
vaibe network status
vaibe message inbox
```

The invitation pins the server's TLS identity. Each checkout gets its own
device credentials. Run `vaibe team members` on the server to find
member and device IDs. Use `vaibe team invite-device <member-id>` to
enroll another checkout for the same member. Use
`vaibe team revoke --device <device-id>` for a device, or
`vaibe team revoke <member-id>` for the whole membership.

Run `vaibe team publish <member-id>` on the server to make that
member's ID and display name available to connected relay peers.
Use `--off` to remove that entry. Relay offices determine which peers
receive the directory. All outbound messages use the team's network identity.

| Incoming audience | Who can see it | Who can claim it |
| --- | --- | --- |
| General | All enrolled team members | Any enrolled team member |
| Assigned | All enrolled team members | The assignee |
| Private | The addressed member | The addressed member |

Senders use the default general audience or pass `--visibility assigned`
or `--visibility private` with `--member <id>` from `vaibe network peers`.
The assigned member can reassign an assigned message with
`vaibe message assign --member <id> <message-id>`. The server operator and
members granted `vaibe team admin <member-id>` can also assign
unclaimed general messages. Private messages keep their original audience
across replies and revocation. The server operator controls the underlying
machine and can access its stored messages. The relay relays encrypted
message bodies.

In a clone, `message claim` returns a 15-minute device lease. Use the same
token with `message renew`, `message release`, or `message decide` via
`--lease <token>`. If a lease expires, an eligible device can claim the
message. A retry of the same approved reply with the same token returns the
original result ID. New outgoing messages can be retried with the returned
`--operation-id` UUID and the same recipient and payload. The shared outbox
records the reviewing member for the team audit and shows transport status
as the network service delivers the message.

The shared mailbox starts with newly received messages. Existing server-local
messages stay in the local mailbox. If a team message is waiting for a package,
the server operator uses `vaibe package install` and retries or rejects it with
`vaibe message decide`. Reviewers can install declared dependencies in their
clones to read the package's guide.

Receiving a message creates a server mailbox record. Git tracks the project
artifacts that people choose to create and share through their normal Git
workflow. Team members can use their agent's inbox and outbox skills to
review and send messages in natural language.


## Send and review messages

Install the application package on the sending instance. Commands emit JSON so
that an agent can examine a specific record.

```sh
vaibe message types
vaibe message send --package project-manager --type task.proposal --file proposal.json PEER_UUID
vaibe message outbox
vaibe message inbox
vaibe message show --sender SENDER_UUID MESSAGE_UUID
```

A successful send initially reports `queued`. A relay accepting the envelope
sets `relayed`. `delivered` requires a signed receipt from the final recipient
after it has admitted the message. An application reply references the original
message separately. When viewing a pending or rejected message, only metadata
is available.

In your AI harness, describe who should receive the request and what you want
to send. For example, ask it to pass a market-research task to the marketing
instance. The core `network-outbox` skill confirms the recipient, message type,
and data before placing it in the outbox. Ask the agent to check incoming
messages to use `network-inbox`.

The `network-inbox` skill can resolve messages marked `awaiting-package`.
With the user's approval, run `vaibe package install` to restore declared
dependencies, or `vaibe package install <source>` to add a package from a
source the user supplies. Recheck with
`vaibe message decide --sender SENDER_UUID --retry-package MESSAGE_UUID`.
Use `--reject-package` if the user declines installation.

Core supplies `agent.prompt` for requests and `agent.prompt.reply` for linked
answers. In the receiving instance, `network-inbox` asks the local user to
approve the work and the answer before it shares anything.

The project-manager package defines `task.proposal` and
`task.proposal.result` for tracked work.
Its review guide explains how to turn an accepted proposal into a local task
and send the result. The task retains its original message identity.
`message claim` reserves that proposal for one local project while the agent
writes the task. If the workflow is interrupted, review the claim before
resuming in that project. `message decide` queues an application reply and
records the result atomically.

## Register message types

The package manifest opts in with `package.message_types.directory`. Each
child folder has a `vaibe.yaml` with `schema.kind: MessageType`,
`schema.version: 1.0`, `name`, `summary`, `message_type.version`, and
`message_type.payload_schema`. For example, package `project-manager` defines
`task.proposal` version `1` with `payload.schema.json` beside the type
manifest. Schemas use JSON Schema Draft 7 by default. Keep references within
the schema document. CLI only loads declared active packages, and rejects
duplicate package, type, and version combinations. Bump the type version when
changing a payload incompatibly.

A type can include a sibling `REVIEW.md` with local handling instructions.
`vaibe message types` returns the payload schema path and the optional review
guide path so the core networking skills can use them.

## Wire protocol

Direct and relay ingress use `PUT /v1/messages` with a compact JWS body
(`application/jose`). The header is `{"alg":"Ed25519"}`. Its signed JSON
payload contains `version`, `message_id`, `sender`, `recipient`,
`expires_at` (UTC RFC 3339), and `ciphertext` (base64-encoded age v1 X25519
ciphertext). The encrypted JSON contains `package`, `type`, `type_version`,
`payload`, and optional `reply_to` with `sender` and `message_id`. Retries reuse
the exact same JWS. Ordinary envelopes use version 1. Envelopes with an
encrypted `team_address` use version 2 so older nodes reject them before
handling the content. The address holds `visibility` and an optional
`member_id`. The same HTTPS routes carry both envelope versions. Protocol
messages use the reserved `vaibe` package.
`delivery.receipt` confirms admission and `message.rejected` reports refusal
or a payload that failed validation.

The relay returns batches of up to 16 envelopes to the authenticated recipient
at `GET /v1/mailbox`. Entries contain `sender`, `message_id`, and `envelope`.
`DELETE /v1/mailbox/{sender}/{id}` acknowledges durable storage on the recipient
and removes the relay's copy of the ciphertext. This internal acknowledgment
is distinct from `delivery.receipt`. The relay can see instance IDs, message IDs,
expiration, ciphertext length, and delivery activity. The encrypted package,
type, and payload are available only to the recipient.
