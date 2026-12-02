title: Container: agents-companion
group: container
order: 21
status: planned Not built. A read-only window on the agents for the operator (D23). Observation channel and technology are decided later (Q23).
summary: The operator's read-only view of the agents, the counterpart of the Kafka companion. What each agent is doing, how much it costs, where it fails. It observes only and cannot change an agent.
---
## Role {#role}

[agents](agents) run unattended, have no inbound port and no database. The agents-companion shows what they are doing, so the operator does not have to read container logs. It is **an operator tool, not part of the product**, like the [Kafka UI](kafka-ui) and the [db-companion](db-companion). Acting on what it shows is the job of the [command-center](command-center).

> **Implementation status.** Not built; neither are the [agents](agents).

## What it shows {#views}

| View | Content | Natural source |
|---|---|---|
| Instances | Each agent instance: type, version, start time, last heartbeat, current job, concurrency, settings version. "No agent online" when stale. | `agent.heartbeat` |
| Pipeline | Stages ([flow](agents#flow)) with throughput, consumer lag and failures per stage; retry and dead-letter counts. | consumer-group lag, `*.retry.*`, `*.dlq` |
| Jobs in flight | What each agent works on, step, elapsed time, progress. | `job.events` |
| Cost | LLM tokens and requests per day, per job, per model; budget left; requests per host. | heartbeat statistics, `extraction_run` |
| Quality | Per run: items found, discarded by the quote and year guards, resolver ambiguities, candidates per outcome. | `job.events` result summaries |
| Connection builder | Pairs considered, candidates produced, accepted and rejected in review, evidence kinds used ([connection builder](agents#connections)). | `job.events` |
| Errors | Recent warnings and errors with the job and message id; the last prompt version and model. | `job.events`, heartbeat |
| Log tail (optional) | Recent structured log lines per instance. | log stream (open) |

## Read-only guarantee {#readonly}

D23. The companion must be unable to influence an agent:

- It **consumes** the topics above and produces nothing. When Kafka ACLs exist (Q14) its principal has read rights only.
- It has no route to the database, no route to the internet and no access to the LLM key.
- If an introspection endpoint on the agents is chosen, that endpoint is read-only by construction (GET, no side effects) and answers only on the internal network.
- It cannot pause, cancel, reconfigure or kill anything. Those actions exist only in the [command-center](command-center#functions).

## Observation channel {#channel}

Open (Q23). The options, none chosen:

| Option | How | Advantage | Cost |
|---|---|---|---|
| A. Bus only | Derive every view from topics (`agent.heartbeat`, `job.events`, consumer-group metadata, dead letters). | No new interface on the agents; fits P1. | Detail is limited to what agents publish; needs heartbeat to carry statistics. |
| B. Introspection endpoint | Each agent serves a read-only status and metrics interface on the internal network. | Rich, immediate state, including in-memory counters. | A second integration path beside Kafka, which P1 only allows for health and metrics ([APIs](apis#health)). |
| C. Both | Bus for history and lag, endpoint for live detail. | Best view. | Both costs. |

The recommendation to test first is A with an enriched heartbeat, because it needs no change to P1. Logs are a separate, optional channel.

## Deployment (proposed) {#deployment}

- Image: decided with the technology.
- Networks: `busnet` and `uinet`. Not on `dbnet`, not on `internet`.
- Host port 8083, loopback only; Kubernetes NodePort 31083; label `timeline/bus-client=true` for the NetworkPolicy. Proposed, not reserved.
- Environment: `KAFKA_BROKERS`, `HTTP_ADDR`; no secrets.
- Same hardening as the other containers ([building blocks](building-blocks#hardening)).

## Open decisions {#open}

Q23 in [quality and roadmap](quality-roadmap#questions): the observation channel (A, B or C), what the heartbeat must carry, whether logs are shown, whether history is kept (a small store of its own, or only what Kafka still retains), and whether it is merged with the Kafka UI as one operator page.
