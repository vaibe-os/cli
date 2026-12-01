# Inter-instance networking

Networking is opt-in. The first release is designed for managed LANs and VPNs.
An instance can exchange messages with multiple peers. Each peer has an
explicit route. Instances keep their own workspaces and share selected message
payloads.

## Enroll instances

Run `vaibe network init` in each instance. Exchange the UUID, `signing_key`, and
`encryption_key` from `vaibe network status` over a trusted channel. Add the peer
to `vaibe.yaml` with its direct HTTPS address.

```yaml
summary: Team workspace for product development.
repository: https://github.com/example/team-workspace
network:
  id: 743d8164-7365-4e51-84e3-6dd017d41c5b
  peers:
    55ea30d1-bcc7-4921-b4cc-71245c203990:
      signing_key: REPLACE_WITH_PEER_SIGNING_KEY
      encryption_key: REPLACE_WITH_PEER_AGE_RECIPIENT
      endpoint: https://development.internal:8433
  package_sources:
    project-manager: github.com/vaibe-os/pkg-projects-management@main
```

Both peers need entries for each other so that replies and confirmations can
travel in the reverse direction. Restart the network processes after changing
the peer configuration. Keep a single active workspace per network UUID. Back
up the identity and SQLite state together and restrict access to the backup.

Issue TLS certificates from a CA trusted by the participants. Node
certificates must have the URI SAN `urn:vaibe:instance:<uuid>` and client
authentication usage. A direct listener needs server authentication usage and
a DNS or IP SAN matching its URL too. A relay server certificate only needs
server authentication usage and the SAN matching its URL. Supply PEM files
via `VAIBE_TLS_CERT`, `VAIBE_TLS_KEY`, and `VAIBE_TLS_CA` or the corresponding
`--tls-cert`, `--tls-key`, and `--tls-ca` flags. Keep the CA signing key, TLS
private keys, and `.vaibe/var/network/` outside version control.

## Run a topology

| Topology | Configuration |
| --- | --- |
| Direct | Configure peer HTTPS origins on both instances. Run `vaibe network serve --listen <lan-ip>:8433` on each receiving host and `vaibe network sync --watch` in each instance. |
| Star | Run `vaibe network relay serve --listen <lan-ip>:8434 --config relay.yaml --state-dir /var/lib/vaibe-relay` on a separate server. In each instance set `network.relay_url` to the relay's HTTPS origin and set `via_relay: true` in the peer entry in place of `endpoint`. Run `vaibe network sync --watch` in each instance. It uses outbound connections. |
| Full mesh | Run the direct setup on each node. Configure both directions for every pair. |

List the relay's allowed members and their Ed25519 public keys in `relay.yaml`.

```yaml
members:
  743d8164-7365-4e51-84e3-6dd017d41c5b: REPLACE_WITH_FIRST_SIGNING_KEY
  55ea30d1-bcc7-4921-b4cc-71245c203990: REPLACE_WITH_SECOND_SIGNING_KEY
```

Run the listeners and watch processes as foreground services under your service
manager. `vaibe network sync` performs a single pass for manual operation. A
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

Use the `network-inbox-review` skill for messages marked `awaiting-package`. If
you approve installing the necessary package, run your chosen
`vaibe package install <source>` and recheck with
`vaibe message decide --sender SENDER_UUID --retry-package MESSAGE_UUID`.
If you decline, use `--reject-package` to discard the retained envelope and
send a rejection. `package_sources` supplies local suggestions for the source.
The message cannot select an installation source.

The project-manager skills `project-task-propose` and
`project-task-proposal-review` handle the task offer and the reply. A locally
accepted proposal retains its original message identity in the new task.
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
