title: Building blocks (containers)
group: general
order: 50
summary: The container catalogue with status, the diagram, networks and ports, images and build, run-time hardening, Docker Compose and Kubernetes deployment, configuration, the repository layout, and the order in which containers are built.
---
## Catalogue {#catalogue}

The system is a set of containers that talk only through Kafka. Each container has its own specification document; this page is the map.

| Container | Role | Kind | Status | Specification |
|---|---|---|---|---|
| web | Presentation: pages, SVG map, query panel, Agent Console, SSE. | long-running | **built**; runs on the store over Kafka, or on a mock without `KAFKA_BROKERS` | [web](web), [web UI](web-ui) |
| command-center | Control plane: agents, settings, budgets, jobs, dead letters, audit. | long-running | planned (D24) | [command-center](command-center) |
| agents | The only component that calls the internet and the LLM. Includes the connection builder. | long-running | planned | [agents](agents) |
| agents-companion | Read-only view of the agents for the operator (D23). | long-running | planned | [agents-companion](agents-companion) |
| store | The only database client: commands, projections, queries, outbox. | long-running | **partly built** (commands, queries, outbox; no projections or lookups yet) | [store](store) |
| kafka | Single KRaft broker, the log of all commands and events. | long-running | **built** | [kafka](kafka) |
| kafka-companion | Kafka UI for operators. | long-running | **built** | [kafka-ui](kafka-ui) |
| db | PostgreSQL + PostGIS, source of truth. | long-running | planned | [db](db) |
| db-companion | Read-only view of the database for the operator (D23). | long-running | planned | [db-companion](db-companion) |
| topics | One-shot job: creates the 34 topics. | one-shot | **built** | [topics](topics) |
| migrate | One-shot job: runs migrations, inserts starter categories. | one-shot | planned | [migrate](migrate) |

Names: the compose service names are `web`, `store`, `kafka`, `kafka-companion`, `topics` (`db` and `db-companion` exist in the compose file; planned: `agents`, `db`, `migrate`, `command-center`, `agents-companion`, `db-companion`). The compose project is `timeline`, so containers are called `timeline-web`, `timeline-kafka-1`, `timeline-kafka-companion`. The web image is called `chronomap-web` for historical reasons (the product name is Chronomap, the repository `timeline`).

## Architecture diagram {#diagram}

```
   [ Browser ]  map, gauge, query panel, Agent Console
       |  HTTP: pages, static files (SSE planned)
       v
   +--------------------+                          +---------------------------+
   | web                | -- commands, queries --> |                           |
   | Go, HTML, SVG      | <-- events, replies ---- |  kafka  (KRaft, 1 broker) |
   +--------------------+                          |  34 topics, volume        |
                                                   |  kafkadata                |
   +--------------------+                          |                           |
   | agents             | -- jobs, candidates ---> |                           |
   | Go workers, LLM    | <-- jobs, replies ------ |                           |
   +---------+----------+                          +------+--------------^-----+
             | HTTPS                                      consume          | produce
         [ Internet:                                      v               |
   Wikipedia, Wikidata,                            +------+--------------+-----+
   Pleiades, GeoNames, LLM API ]                   | store                     |
                                                   | the ONLY database client  |
   +--------------------+                          +-------------+-------------+
   | kafka-companion    | -- reads topics -------->               | SQL (dbnet)
   | Kafka UI :8081     |                                         v
   +--------------------+                          +-------------+-------------+
                                                   | db  PostgreSQL + PostGIS  |
   topics (one-shot) creates the topics            | volume pgdata             |
   migrate (one-shot) creates the schema           +---------------------------+
```

Planned additions (not in the picture above, decided later): `command-center` on `busnet`, controlling agents and settings through Kafka; `agents-companion` on `busnet`, reading `agent.heartbeat` and `job.events`; `db-companion` on `dbnet`, reading the database through a read-only role. The three companions (Kafka UI, agents, db) only observe; control exists only in the command-center (D23, D24).

Rule of the picture: there is no arrow from web or agents to db. The only way to the database is a Kafka message to store. In the current build web, store, db, kafka, kafka-companion and topics exist. web talks to store over Kafka only when `KAFKA_BROKERS` is set; it has no database credentials.

## Networks and ports {#ports}

### Networks {#networks}

| Network | Members | Properties |
|---|---|---|
| `busnet` | web, agents, store, kafka, kafka-companion, topics | Docker `internal: true`: no route to the outside, no published ports. Kafka is reachable only here, as `kafka:9092`. |
| `uinet` | web, kafka-companion (planned: command-center, agents-companion, db-companion) | Ordinary bridge. It exists because ports cannot be published from an internal network; it carries only the host-facing ports. |
| `dbnet` (planned) | store, db, migrate, db-companion | Internal. Web, agents, kafka and the other companions are not on it. The db-companion is the only member besides the store pair, and reads only (D23). |
| `internet` (planned) | agents | The only container with outbound access. |
| `hostnet` (debug only) | kafka | Added by `docker-compose.debug.yml` to publish 9094. |

### Ports {#ports-table}

All host ports bind to 127.0.0.1 only (D11). Port 8080 is intentionally not used on the host because other tools on the same machine use it (D20). The three planned containers have **proposed** ports only; they are not reserved and are fixed when each container is built.

| Service | Container port | Docker host port | Kubernetes |
|---|---|---|---|
| web | 8080 | `127.0.0.1:8086` (`WEB_PORT` overrides) | Service NodePort 31086; `make web` forwards to 127.0.0.1:8086 |
| kafka-companion | 8080 | `127.0.0.1:8081` | NodePort 31081; `make ui` forwards to 127.0.0.1:8081 |
| kafka, internal listener | 9092 | not published | ClusterIP None (headless), `kafka:9092` |
| kafka, debug listener | 9094 | `127.0.0.1:9094` with the debug override | `make debug` port-forwards `pod/kafka-0` to 127.0.0.1:9094 |
| kafka, controller | 9093 | not published | not exposed |
| command-center (proposed) | 8080 | `127.0.0.1:8087` | NodePort 31087 |
| db-companion (proposed) | tool-specific | `127.0.0.1:8082` | NodePort 31082 |
| agents-companion (proposed) | tool-specific | `127.0.0.1:8083` | NodePort 31083 |

The Docker stack and `make web` share host port 8086: stop one before using the other, or set `WEB_PORT`. On kind, `localhost:31086` does not work (kind publishes a fixed set of ports); use a node IP or `make web`.

## Images and build {#images}

D13: one Dockerfile per binary, next to the code it builds. D14: Kafka images are thin layers over upstream. Images are built locally and tagged `0.1`; there is no registry.

| Image | Dockerfile | Base | Size | Notes |
|---|---|---|---|---|
| `chronomap-web:0.1` | `cmd/web/Dockerfile` | build `golang:1.23-alpine`, run `gcr.io/distroless/static-debian12:nonroot` | 11 MB | Static binary, user `nonroot`. Build context is the repository root (needs `go.mod`, `internal/`, `data/`). |
| `timeline-kafka:0.1` | `kafka/Dockerfile` | `apache/kafka:3.8.0` (build arg `KAFKA_VERSION`) | 382 MB | KRaft roles, listeners, limits, retention baked in. Reused by the topics job. |
| `timeline-kafka-companion:0.1` | `kafka/companion/Dockerfile` | `provectuslabs/kafka-ui:v0.7.2` (build arg `KAFKA_UI_VERSION`) | 291 MB | Cluster name and `DYNAMIC_CONFIG_ENABLED=false` baked in. |
| `chronomap-store` | `cmd/store/Dockerfile` | same pattern as web | | Built. The `migrate` and `topics` subcommands are planned. |
| `chronomap-agents` (planned) | `cmd/agents/Dockerfile` | same pattern as web | | |
| `chronomap-command-center`, the two companion images (planned) | not decided | not decided | | Technology and packaging are decided later (Q22 to Q24); D14 (thin images over upstream) applies if an off-the-shelf tool is chosen. |

Build commands: `docker compose build` in `deployments/docker`; `make image CONTEXT=<ctx>` in `deployments/k8s` (builds all three images, and loads them with `kind load` for `kind-*` contexts); `make -C kafka build|broker|companion|load|images`.

The `.dockerignore` excludes `bin/` and `*.test`.

## Run-time hardening {#hardening}

P11. What the built containers already do:

| Measure | web | kafka | kafka-companion |
|---|---|---|---|
| Non-root user | 65532 | 1000 | 1000 |
| Read-only root file system | yes | no (writes the log volume) | no |
| `cap_drop: ALL` / `capabilities.drop: [ALL]` | yes | Kubernetes yes | Kubernetes yes |
| `no-new-privileges` | Compose yes | no | no |
| `seccompProfile: RuntimeDefault` | Kubernetes yes | Kubernetes yes | Kubernetes yes |
| Resource limits | memory 256 Mi (Kubernetes) | memory 1536 Mi | memory 768 Mi |
| Health check | `web -healthcheck` (Compose), `/healthz` probes (Kubernetes) | `kafka-broker-api-versions.sh` | `/actuator/health` readiness (Kubernetes) |
| Restart policy | `unless-stopped` | `unless-stopped` | `unless-stopped` |

## Docker Compose {#compose}

Directory `deployments/docker`: `docker-compose.yml`, `docker-compose.debug.yml`, `Makefile`. Project name `timeline`.

| Make target | Effect |
|---|---|
| `make up` | Start kafka, wait until healthy, run topics, start Kafka UI. (The web service is started with `docker compose up -d --build web`.) |
| `make topics` | Run the topics job again (idempotent). |
| `make debug` | As `up`, but publish Kafka on 127.0.0.1:9094. |
| `make down` | Stop the containers, keep the volume. |
| `make logs`, `make ui-logs`, `make ps` | Inspect. |
| `make reset` | Stop and **delete** the `kafkadata` volume. |

Current services: `kafka` (healthcheck, volume `kafkadata`), `topics` (one-shot, depends on kafka healthy, bind-mounts `kafka/create-topics.sh`), `kafka-companion`, `db`, `db-companion`, `store` (busnet and dbnet, secret `db_store_password`, read-only root, healthcheck), `web` (starts after store; `KAFKA_BROKERS` from `WEB_KAFKA_BROKERS`, default `kafka:9092`). Planned services (store, agents, db, migrate and the networks they need) are specified in [the target compose additions](building-blocks#compose-target). Start order: kafka and db healthy, then topics and migrate complete, then store, then web and agents.

### Target additions {#compose-target}

These services and networks are added when their containers exist. Secrets (LLM key, database password) come from Docker secrets or an env file that is not committed; only store sees the database password and only agents see the LLM key.

```include target-additions.yml
```

## Kubernetes {#k8s}

Directory `deployments/k8s`, namespace `timeline`, assembled by `kustomization.yaml` (it needs `--load-restrictor LoadRestrictionsNone` because `create-topics.sh` lives in `kafka/`; the Makefile passes it). The Makefile default context is `orbstack`; override with `CONTEXT=<name>` (this machine uses `kind-mk`).

| Manifest | Content |
|---|---|
| `namespace.yaml` | Namespace `timeline`. |
| `kafka.yaml` | Headless Service `kafka`; StatefulSet `kafka` (1 replica, `enableServiceLinks: false`, startup and readiness probes, volumeClaimTemplate `kafkadata` 5 Gi). |
| `networkpolicy.yaml` | Only pods labelled `timeline/bus-client=true` may reach kafka on 9092. This is the Kubernetes counterpart of `busnet`. Enforced only if the CNI supports NetworkPolicy. |
| `topics-job.yaml` | Job `topics` (backoffLimit 12, TTL 1 h); the script comes from ConfigMap `create-topics`, generated by kustomize from `kafka/create-topics.sh`. |
| `kafka-companion.yaml` | Deployment plus NodePort Service 31081. |
| `web.yaml` | Deployment (`readOnlyRootFilesystem`, non-root 65532) plus NodePort Service 31086. Labelled `timeline/bus-client=true`, ready for when it uses Kafka. |

| Make target | Effect |
|---|---|
| `make image` | Build the web and Kafka images; load into kind when the context is `kind-*`. |
| `make up` | Delete the old topics Job, apply the kustomization, wait for rollouts and the Job, print the topic list. |
| `make web`, `make ui`, `make debug` | Port-forward web (8086), Kafka UI (8081), Kafka debug (9094). |
| `make down` | Remove everything but keep the volume claim. |
| `make reset` | Delete the whole namespace, **including the data volume**. |
| `make render`, `make logs`, `make ps` | Print manifests, follow Kafka log, list objects. |

**Redeploy after a code change.** Image tags do not change (`:0.1`) and `kubectl apply` sees no difference, so rebuild and restart explicitly: `make image CONTEXT=<ctx>` then `kubectl --context <ctx> -n timeline rollout restart deployment/web`. In Docker: `docker compose up -d --build web`.

## Configuration {#config}

Environment variables per container (target; built ones marked).

| Container | Variables |
|---|---|
| web | `HTTP_ADDR` (built, default `:8080`), `KAFKA_BROKERS` (built; unset means the mock); planned: `DEFAULT_DECADE`, `MAP_PROJECTION`, `CACHE_TTL`, `QUERY_TIMEOUT`, `MAX_MANUAL_JOBS`. Compose-only: `WEB_PORT`. |
| command-center (planned) | `KAFKA_BROKERS`, `HTTP_ADDR`. No secrets. Everything else is stored as settings. |
| db-companion (planned) | Database host, name, read-only role, password file. |
| agents-companion (planned) | `KAFKA_BROKERS`, `HTTP_ADDR`, and the channel chosen for Q23. |
| agents | `KAFKA_BROKERS`, `AGENT_CONCURRENCY`, `AGENT_TYPES`, `SCHEDULER` (on or off), `LLM_PROVIDER`, `LLM_BASE_URL`, `LLM_MODEL`, `LLM_API_KEY_FILE`, `MAX_TOKENS_PER_DAY`, `ALLOWED_DOMAINS`, `CONTACT_EMAIL`. |
| store | `KAFKA_BROKERS`, `DB_URL`, `DB_PASSWORD_FILE`, `HEALTH_ADDR`, `OUTBOX_POLL_INTERVAL`, `PROCESSED_RETENTION` (all built). |
| kafka | Baked into the image; per deployment: `KAFKA_ADVERTISED_LISTENERS`, `KAFKA_CONTROLLER_QUORUM_VOTERS` ([kafka](kafka#config)). |
| kafka-companion | Baked: cluster name, `DYNAMIC_CONFIG_ENABLED=false`. Per deployment: `KAFKA_CLUSTERS_0_BOOTSTRAPSERVERS`. |

## Repository layout {#repo}

```
timeline/                       (Go module "chronomap", go 1.22)
  cmd/
    web/            main.go, Dockerfile                      built
    agents/         (planned)
    store/          main.go, Dockerfile                      built (run only; migrate, topics planned)
  internal/
    model/          cohort, category, query, FormatYear, Fold   built (reduced)
    mock/           in-memory Backend + seed data                built (temporary)
    mapsvg/         Equal Earth projection, SVG rendering        built
    web/            handlers, templates/, static/                built
    bus/            envelope, topics, messages, Kafka, request/reply   built
    store/          command handlers, queries, outbox, service   built
    remote/         Kafka-backed web Backend                     built
    agents/ ...                                                  planned
  data/naturalearth/  countries.geojson (embedded)               built
  kafka/            Dockerfile, Makefile, create-topics.sh, companion/Dockerfile   built
  deployments/
    docker/         docker-compose.yml, docker-compose.debug.yml, Makefile
    k8s/            manifests, kustomization.yaml, Makefile
  migrations/       (planned)
  projects/         this specification (src/*.md -> .txt and .html, build.py)
  reports/          day-NN-report.txt
```

## Build order {#build-order}

D16: build the visible part first, against a seam. The order actually followed and the order ahead:

| Step | Release | Content | State |
|---|---|---|---|
| 1 | v0.3.01 | Kafka image, compose and Kubernetes, topics job | done |
| 2 | v0.3.02 | Kafka UI companion | done |
| 3 | v0.3.03 | web container on a mock: Map and Agents tabs, query panel, review | done |
| 4 | v0.3.04 | Repository re-arrangement, own Kafka images, map zoom and pan, live query, time gauge | done |
| 5 | v0.3.05 | `internal/bus` (envelope, Kafka client, request/reply, retry and dead letter) | done (no in-memory double; tests use fakes) |
| 6 | v0.3.05 | store and db, command handlers, outbox, fixed query kinds; web switches from the mock to request/reply with `KAFKA_BROKERS` | done in part: no job projections, lookups, AST compiler or Kubernetes manifest for store |
| 7 | next | agents: Wikidata path, Resolver, review in the console | planned |
| 8 | later | LLM extraction, full query vocabulary, bucket-ruler gauge, polish, hardening | planned |
| 9 | unscheduled | command-center, the db and agents companions, connections and the connection builder (D22 to D26) | specified, technology open |

The detailed roadmap is in [quality and roadmap](quality-roadmap#roadmap).

## Deployment rules {#deployment}

1. The same image runs on Compose and Kubernetes; only the descriptors differ ([D15](principles-goals#decisions)).
2. Shared settings live in the image; per-deployment values live in the descriptor.
3. Nothing is published except web and Kafka UI, and only on loopback. There is no login (D11); before any non-local deployment add authentication, rate limiting, Kafka ACLs and TLS (Q14).
4. Backups (planned): nightly `pg_dump` of db to a mounted volume; `kafkadata` is included in the volume backup. The Kafka log is not a backup of record but can rebuild projections.
5. After a pull, rebuild what changed and restart (see "Redeploy" above).
