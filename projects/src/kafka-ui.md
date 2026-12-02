title: Container: kafka-companion (Kafka UI)
group: container
order: 50
status: built Image timeline-kafka-companion:0.1 (291 MB) on Docker Compose and Kubernetes, http://127.0.0.1:8081.
summary: The operator's window on the bus: Provectus Kafka UI in a thin image of our own. Browse topics, messages, consumer groups and dead letters. Fixed configuration, loopback only.
---
## Role {#role}

kafka-companion lets a developer or operator look inside Kafka: the 34 topics, the messages on them, consumer groups and lag, and the dead-letter topics ([failure handling](event-driven-design#topics-failure)). It is not part of the product and no other container depends on it. It consumes any topic for display and produces nothing.

## Image {#image}

D14. `kafka/companion/Dockerfile` builds `timeline-kafka-companion:0.1` from `provectuslabs/kafka-ui:${KAFKA_UI_VERSION}` (default v0.7.2). 291 MB. Baked in:

| Variable | Value | Why |
|---|---|---|
| `KAFKA_CLUSTERS_0_NAME` | `timeline` | The cluster name shown in the UI. |
| `DYNAMIC_CONFIG_ENABLED` | `false` | The UI cannot add clusters or change its own configuration at run time. |

Set per deployment: `KAFKA_CLUSTERS_0_BOOTSTRAPSERVERS=kafka:9092`. Build with `make -C kafka companion` ([kafka](kafka#build)).

## Deployment {#deployment}

| Aspect | Docker Compose | Kubernetes |
|---|---|---|
| Descriptor | service `kafka-companion`, container `timeline-kafka-companion` | `deployments/k8s/kafka-companion.yaml` |
| Access | `127.0.0.1:8081` (container port 8080) | NodePort 31081; `make ui` forwards to 127.0.0.1:8081 |
| Networks | `busnet` (reaches `kafka:9092`) and `uinet` (carries the published port, because `busnet` is internal) | pod label `timeline/bus-client=true` so the NetworkPolicy allows it |
| Start | after kafka is healthy | Deployment, 1 replica |
| Health | none in Compose | readiness probe `/actuator/health` |
| Resources | none set | request 100m CPU and 384 Mi, limit 768 Mi |

On Kubernetes the pod runs as user 1000 with no privilege escalation, all capabilities dropped and the `RuntimeDefault` seccomp profile.

## Companion family {#family}

The Kafka UI is the first of three read-only operator tools (D23): [db-companion](db-companion) for the database and [agents-companion](agents-companion) for the agents. They observe; acting on what they show is the job of the [command-center](command-center). The Kafka UI has the broadest reach of the three, because every message passes the bus.

## Security {#security}

- Published on loopback only (D11). There is no login: anyone who can reach the port can read every message, so do not publish it beyond the local machine.
- Its own configuration is fixed, but the broker has no ACLs yet (Q14), so the UI can do whatever the broker allows. Treat it as an admin tool.
- On the network it is only a bus client plus the `uinet` port ([networks](building-blocks#networks)).

## Typical use {#use}

- Check that the topics job ran: the topic list shows 34 topics.
- Watch a job: `job.events` messages, keyed by `job_id`.
- Find failures: open `<topic>.dlq` and read the error attached to the message.
- Check lag of the `store` and `agents` consumer groups when those containers exist.
