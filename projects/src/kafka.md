title: Container: kafka
group: container
order: 40
status: built Single KRaft broker, image timeline-kafka:0.1 (382 MB), on Docker Compose and Kubernetes. Used by web and store; agents are not built.
summary: The message broker: one Apache Kafka node in KRaft mode, the durable log of all commands and events. Image, listeners, limits, retention, the differences between Compose and Kubernetes, the topic script and the build Makefile.
---
## Role {#role}

kafka is the only integration path between containers (G12, [event-driven design](event-driven-design#why)). One container acts as broker and controller (KRaft, no ZooKeeper). It keeps the log of all commands and events; the log can rebuild projections if the database is rebuilt ([reliability](event-driven-design#reliability)).

Q13 (open): Apache Kafka as built, or Redpanda (lighter, same API). Default: Apache Kafka.

## Image {#image}

D14. `kafka/Dockerfile` builds `timeline-kafka:0.1` from `apache/kafka:${KAFKA_VERSION}` (default 3.8.0). It adds only an `ENV` block with the settings that are the same in every deployment. Size 382 MB. The topics job reuses this image ([topics](topics)).

| Variable | Value | Meaning |
|---|---|---|
| `KAFKA_NODE_ID` | 1 | Node id. |
| `KAFKA_PROCESS_ROLES` | `broker,controller` | One node does both. |
| `KAFKA_LISTENERS` | `INTERNAL://:9092,CONTROLLER://:9093,EXTERNAL://:9094` | Three listeners. |
| `KAFKA_LISTENER_SECURITY_PROTOCOL_MAP` | all `PLAINTEXT` | No TLS or SASL yet (Q14). |
| `KAFKA_INTER_BROKER_LISTENER_NAME` | `INTERNAL` | |
| `KAFKA_CONTROLLER_LISTENER_NAMES` | `CONTROLLER` | |
| `KAFKA_LOG_DIRS` | `/var/lib/kafka/data` | The volume mount. |
| `KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR`, `KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR`, `KAFKA_TRANSACTION_STATE_LOG_MIN_ISR` | 1 | Single broker. |
| `KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS` | 0 | Fast start of consumer groups. |
| `KAFKA_MESSAGE_MAX_BYTES`, `KAFKA_REPLICA_FETCH_MAX_BYTES` | 1048576 | 1 MB messages. |
| `KAFKA_LOG_RETENTION_HOURS` | 720 | 30 days (Q16). |
| `KAFKA_AUTO_CREATE_TOPICS_ENABLE` | false | Topics exist only through the script. |
| `KAFKA_NUM_PARTITIONS` | 6 | Default partitions. |

## Listeners {#listeners}

| Listener | Port | Used by | Published |
|---|---|---|---|
| INTERNAL | 9092 | every container, as `kafka:9092` | no (Compose: only on `busnet`; Kubernetes: headless Service) |
| CONTROLLER | 9093 | the node itself | no |
| EXTERNAL | 9094 | a developer's tools on the host | only with the debug override (Compose) or `make debug` (Kubernetes), always on 127.0.0.1 |

## Configuration per deployment {#config}

Only two variables differ and are set by the descriptors, not by the image:

| Variable | Docker Compose | Kubernetes |
|---|---|---|
| `KAFKA_ADVERTISED_LISTENERS` | `INTERNAL://kafka:9092,EXTERNAL://localhost:9094` | the same value |
| `KAFKA_CONTROLLER_QUORUM_VOTERS` | `1@kafka:9093` | `1@localhost:9093` (the pod name must not be needed while starting) |

| Aspect | Docker Compose | Kubernetes |
|---|---|---|
| Descriptor | service `kafka` in `deployments/docker/docker-compose.yml` | `deployments/k8s/kafka.yaml` |
| Workload | one container, `restart: unless-stopped` | StatefulSet, 1 replica |
| Network | `busnet` (internal) | headless Service `kafka`, `publishNotReadyAddresses: true`; NetworkPolicy allows only pods labelled `timeline/bus-client=true` |
| Storage | volume `kafkadata` | volumeClaimTemplate `kafkadata`, 5 Gi |
| Health | `nc -z 127.0.0.1:9092` every 30 s, start period 20 s, 12 retries (the heavier `kafka-broker-api-versions.sh` check is commented out in the file) | `kafka-broker-api-versions.sh` as startup probe (12 x 10 s) and readiness probe |
| Resources | none set | request 250m CPU and 768 Mi, limit 1536 Mi |
| User | image default | 1000, `fsGroup` 1000, `enableServiceLinks: false` (a Service named `kafka` would inject a bogus `KAFKA_PORT`), capabilities dropped, `RuntimeDefault` seccomp |

## Data and reset {#data}

The log lives in `kafkadata`. `make down` keeps it; `make reset` deletes it (Compose: the volume; Kubernetes: the namespace including the claim). After a reset run the topics job again.

## Topic script {#topics-script}

`kafka/create-topics.sh` creates the 44 topics, is idempotent (`--if-not-exists`) and is safe to run on every start. Defaults: 6 partitions, replication factor 1. Special cases: `dictionary.changed` has `cleanup.policy=compact`; the four request/reply topics have `retention.ms=86400000` (1 day); the seven pipeline topics (the five of before 0.6, plus `chat.messages` and `agent.log`) each get `.retry.1m`, `.retry.10m`, `.retry.1h` and `.dlq`. `KAFKA_BROKERS` (default `kafka:9092`) selects the broker. The catalogue is in [event-driven design](event-driven-design#topics); the runner is the [topics](topics) job. Later the script moves into the store image (`store topics`).

## Build {#build}

`kafka/Makefile`, run from `kafka/`:

| Target | Effect |
|---|---|
| `make build` | Build both images (broker and companion). |
| `make broker` | `docker build` of `timeline-kafka:$(TAG)` with `KAFKA_VERSION`. |
| `make companion` | The Kafka UI image ([kafka-ui](kafka-ui#image)). |
| `make load` | `build`, then `kind load docker-image` into the cluster `KIND_CLUSTER` (default `orbstack`; this machine uses `mk`). |
| `make images` | Print the two tags. |

Variables: `TAG` (0.1), `KAFKA_VERSION` (3.8.0), `KAFKA_UI_VERSION` (v0.7.2).

## Debug access {#debug}

- Compose: `make debug` in `deployments/docker` adds `docker-compose.debug.yml`, which publishes `127.0.0.1:9094`.
- Kubernetes: `make debug CONTEXT=<ctx>` port-forwards `pod/kafka-0` to 127.0.0.1:9094.
- Operator view: [Kafka UI](kafka-ui).

## Risks and open points {#risks}

- 382 MB image, 768 Mi to 1.5 Gi memory on Kubernetes; Redpanda is the lighter alternative (Q13).
- No TLS, SASL or ACLs; acceptable only for a single local user (D11, Q14). The table in [event-driven design](event-driven-design#rules) is what ACLs will enforce.
- A single broker means no replication: the volume backup is the safety net ([deployment rules](building-blocks#deployment)).
