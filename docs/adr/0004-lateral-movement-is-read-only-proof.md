# Lateral movement is read-only proof-of-crossing on remote services

The lateral-movement family authenticates to in-scope services with operator-curated credentials. Decision: tools may run a FIXED set of read-only proof commands on the remote host (`id`, `hostname`, share listing) — the crossing is proven by successful authentication plus command output. The agent never chooses what executes on another machine; arbitrary remote command execution, payload delivery to remote hosts, and any state modification are out. This extends ADR 0003 (verification stops at proof) to remote hosts and keeps ADR 0002 intact (delivery payloads stay unexecuted everywhere).

## Considered Options

- **Agent-chosen remote execution** — rejected: makes the agent the operator of offensive code on another machine; no structural gate can bound that.
- **Payload delivery + remote execution chain** — rejected: delivery payloads are never executed anywhere (ADR 0002), and a remote host is not an exception.

## Consequences

Remote tools carry a fixed proof-command set; adding a command means changing this ADR's fixed set explicitly. Credential reuse is proven per service; found credentials never auto-chain (credential_exposed discipline) — they enter as operator-curated attachments.
