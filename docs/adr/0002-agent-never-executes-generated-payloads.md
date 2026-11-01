# The agent never executes generated delivery payloads

The red-team wave builds a payload & delivery chain at simulation grade: artifacts are generated, hosted on the operator's simulation listener, and fetched by authorized targets (ATT&CK T1105 simulation). Decision: the boundary is absolute — generation, hosting, fetching, and encoding are tool work; **executing a generated payload is never tool work**. Running an artifact on any machine, including the operator's own lab host, is a human action performed by the operator. This hardens wave-1's out-of-scope line ("no stagers, no persistence, no anti-analysis delivery") from a scoping remark into a standing rule that shapes every future red-team ticket.

## Considered Options

- **Local-lab execution simulation** — the agent runs generated droppers on the operator's own machine to observe behavior. Rejected for this wave: it makes the agent the operator of offensive code, with blast radius no structural gate can constrain (the class gates authorize, they do not contain).
- **Boundary per tool** — some tools may execute, others not. Rejected: per-tool lines erode; a single absolute boundary is auditable and easy to state.

## Consequences

Delivery artifacts are data and are treated as such: simulation markers embedded, execution reserved to the operator, and any ticket proposing agent-side execution must supersede this ADR explicitly, not nibble at it.
