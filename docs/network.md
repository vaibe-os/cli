# Inter-instance networking

Networking is opt-in. The first release is designed for managed LANs and VPNs.
An instance can exchange messages with multiple peers. Each peer has an
explicit route. Instances keep their own workspaces and share selected message
payloads.

## Pair two instances directly

On Alice, choose an address Bob can reach. On the same computer, give each
instance a different loopback port.

```sh
vaibe network init --listen 127.0.0.1:18433
vaibe network start
vaibe network invite
```

Send the printed invitation to Bob privately. Bob runs these commands in
his instance.

```sh
vaibe network init --listen 127.0.0.1:18434
vaibe network start
vaibe network join 'VAIBE_INVITATION_LINK'
```

`vaibe network peers` shows the new peer on each side. Invitations expire
after 15 minutes. A link can enroll one peer, and that peer can retry the same
enrollment until the link expires. The invitation includes Alice's certificate
fingerprint. The two instances verify and save each other's certificate
fingerprints, message keys, addresses, names, and summaries during pairing.

On different hosts, use reachable LAN or VPN addresses in `network init --listen`.
When an instance listens on a wildcard address or advertises a different
address, pass its reachable HTTPS origin with `network invite --endpoint` or
`network join --endpoint`. Reinitialize the listener's address before starting
it if its bind address changes.

## Configure peers manually

Run `vaibe network init` in each instance. Exchange the UUID, `signing_key`, and
`encryption_key` from `vaibe network status` over a trusted channel. Add the peer
to `vaibe.yaml` with its direct HTTPS address.

```yaml
summary: Team workspace for product development.
repository: https://github.com/example/team-workspace
network:
  id: 743d8164-7365-4e51-84e3-6dd017d41c5b
  listen: 127.0.0.1:8433
  peers:
    55ea30d1-bcc7-4921-b4cc-71245c203990:
      signing_key: REPLACE_WITH_PEER_SIGNING_KEY
      encryption_key: REPLACE_WITH_PEER_AGE_RECIPIENT
      endpoint: https://development.internal:8433
```

Both peers need entries for each other so that replies and confirmations can
travel in the reverse direction. Restart the network processes after changing
the peer configuration. Keep a single active workspace per network UUID. Back
up the identity and SQLite state together and restrict access to the backup.

Issue TLS certificates from a CA trusted by the participants. Node
certificates must have the URI SAN `urn:vaibe:instance:<uuid>` and client
authentication usage. A direct listener needs server authentication usage and
a DNS or IP SAN matching its URL too. A relay server certificate only needs
server authentication usage and the SAN matching its URL. For an instance,
save its certificate, its private key, and the trusted CA certificate as
`tls.crt`, `tls.key`, and `ca.crt` in `.vaibe/var/network/`. Supply other paths
via `VAIBE_TLS_CERT`, `VAIBE_TLS_KEY`, and `VAIBE_TLS_CA` or the corresponding
`--tls-cert`, `--tls-key`, and `--tls-ca` flags. A relay uses those flags or
environment variables. Keep the CA signing key and TLS private keys outside
version control.

## Connect instances through a coordinator

The coordinator uses its own directory and can run without an instance.
In that directory, initialize it and start it in the background.

```sh
vaibe network relay init
vaibe network relay isolation create team
vaibe network relay start
```

Run `vaibe network relay invite team` once per instance. Share each printed link
privately with its intended recipient. A link expires after 15 minutes
and admits one instance to the named isolation. On different hosts, initialize the coordinator with
a reachable LAN or VPN address using `--listen`. When binding to a wildcard
or using a different public address, set its HTTPS origin with `--endpoint`.

In each instance, run `vaibe network init` if needed and join with its own link:

```sh
vaibe network relay join 'INVITATION_FROM_THE_COORDINATOR'
```

For peers already paired directly, run `vaibe network relay route <peer-name>`
on each side. The original direct endpoint stays available through
`vaibe network relay route --direct <peer-name>`. For new peers with no direct
connection, exchange public contact links using `vaibe network relay contact`
and import the other instance's link with
`vaibe network relay connect '<peer-contact-link>'`. Verify contact links over
a trusted channel. The enrollment link authorizes access to the coordinator.
The contact link establishes trust in the other instance's message keys.

Run `vaibe network start` in each instance. Restart an already running
instance after switching between relay-only and direct networking.
Relay-only instances make outbound connections. The coordinator keeps
encrypted messages for offline recipients until they synchronize or the
messages expire. Stop it with `vaibe network relay stop` in the same directory.
The coordinator writes its background log to `.vaibe-relay/relay.log`.
Use `vaibe network relay serve` to run the listener in the foreground.

### Overlapping isolations

The managed coordinator accepts a message only when its sender and recipient
share at least one isolation. An isolation can contain any number of instances.
An instance can join multiple isolations using separate invitation links.

For example, create `abc`, `ad`, and `dc` and invite A, B, and C into `abc`,
A and D into `ad`, and D and C into `dc`. A, B, and C can exchange messages
with one another. D can exchange messages with A and C. B and D have no common
isolation. Joining multiple isolations gives an instance access to its peers in
those groups. The coordinator never combines those groups into a single group.

`vaibe network relay isolation list` shows isolation names and member counts
from the coordinator directory. Instances still use trusted peer contacts.
The coordinator exposes no membership directory to participating instances.
Existing managed coordinators require fresh invitations scoped to an isolation.
Enrolled identities and their keys are retained when they join the isolation.

## Run a topology

| Topology | Configuration |
| --- | --- |
| Direct | Configure peer HTTPS origins and set `network.listen` on each host. Run `vaibe network start` in each instance for receiving and synchronization. |
| Star | Run a coordinator and connect instances using its invitation links. |
| Full mesh | Run the direct setup on each node. Configure both directions for every pair. |

For a single manually administered CA-based relay group, list its members and
their Ed25519 public keys in `relay.yaml`. Run
`vaibe network relay serve --config relay.yaml --state-dir <dir>` with the TLS
options under [Configure peers manually](#configure-peers-manually). Use a
separate state directory for this mode.
On each instance set `network.relay_url` and select `via_relay: true` for the
appropriate peers.

```yaml
members:
  743d8164-7365-4e51-84e3-6dd017d41c5b: REPLACE_WITH_FIRST_SIGNING_KEY
  55ea30d1-bcc7-4921-b4cc-71245c203990: REPLACE_WITH_SECOND_SIGNING_KEY
```

Run `vaibe network start` to run the listener and synchronization in the
background. Run `vaibe network stop` in the same instance to stop it. Logs are
in `.vaibe/var/network/network.log`. Use `vaibe network start --foreground`
under a service manager or to follow the output directly.
`vaibe network serve` runs the direct listener on its own. The listener
defaults to `127.0.0.1:8433` and `--listen` overrides `network.listen`.
`vaibe network sync` performs a single pass for manual operation. A
relay handles at most 1,000 waiting messages per recipient. Envelopes expire
after seven days by default and are limited to 256 KiB. Track failures through
sync stderr and message status. Before using a public relay, validate certificate
revocation, rate limits, and queue backup restoration in the deployment.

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

## Protocol version 1

Direct and relay ingress use `PUT /v1/messages` with a compact JWS body
(`application/jose`). The header is `{"alg":"Ed25519"}`. Its signed JSON
payload contains `version`, `message_id`, `sender`, `recipient`,
`expires_at` (UTC RFC 3339), and `ciphertext` (base64-encoded age v1 X25519
ciphertext). The encrypted JSON contains `package`, `type`, `type_version`,
`payload`, and optional `reply_to` with `sender` and `message_id`. Retries reuse
the exact same JWS. Protocol messages use the reserved `vaibe` package.
`delivery.receipt` confirms admission and `message.rejected` reports refusal
or a payload that failed validation.

The relay returns batches of up to 16 envelopes to the authenticated recipient
at `GET /v1/mailbox`. Entries contain `sender`, `message_id`, and `envelope`.
`DELETE /v1/mailbox/{sender}/{id}` acknowledges durable storage on the recipient
and removes the relay's copy of the ciphertext. This internal acknowledgment
is distinct from `delivery.receipt`. The relay can see instance IDs, message IDs,
expiration, ciphertext length, and delivery activity. The encrypted package,
type, and payload are available only to the recipient.
