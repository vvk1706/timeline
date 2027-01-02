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
| command-center | Control plane: Data, Events, Agents, Controls (Edit Enabled; rest mock). | long-running | **partly built** (0.7, stage 1) | [command-center](command-center) |
| agents | The only component that calls the internet and the LLM (Gemini). Four agents: concierge, researcher, resolver and (0.7, interim) the connection builder. | long-running | **partly built** (0.6-0.7: no fetching or scheduler) | [agents](agents) |
| agents-companion | Read-only view of the agents for the operator (D23). | long-running | planned | [agents-companion](agents-companion) |
| store | The only database client: commands, projections, queries, outbox. | long-running | **partly built** (commands, queries, outbox, conversations, settings; no job projections or lookups yet; Compose and Kubernetes) | [store](store) |
| kafka | Single KRaft broker, the log of all commands and events. | long-running | **built** | [kafka](kafka) |
| kafka-companion | Kafka UI for operators. | long-running | **built** | [kafka-ui](kafka-ui) |
| db | PostgreSQL + PostGIS, source of truth. | long-running | **built** (Compose and Kubernetes; schema and mock data from init scripts) | [db](db) |
| db-companion | Read-only view of the database for the operator (D23). | long-running | **built** (pgAdmin 4, Compose and Kubernetes) | [db-companion](db-companion) |
| topics | One-shot job: creates the 44 topics. | one-shot | **built** | [topics](topics) |
| migrate | One-shot job: runs migrations, inserts starter categories. | one-shot | planned (the db init scripts do this on the first start) | [migrate](migrate) |

Names: the compose service names are `web`, `store`, `kafka`, `kafka-companion`, `topics` (also built: `db`, `db-companion` and, since 0.6, `agents`; planned: `migrate`, `command-center`, `agents-companion`). The compose project is `timeline`, so containers are called `timeline-web`, `timeline-kafka-1`, `timeline-kafka-companion`. The web image is called `chronomap-web` for historical reasons (the product name is Chronomap, the repository `timeline`).

## Architecture diagram {#diagram}

```
   [ Browser ]  map, gauge, query panel, Agent Console
       |  HTTP: pages, static files (SSE planned)
       v
   +--------------------+                          +---------------------------+
   | web                | -- commands, queries --> |                           |
   | Go, HTML, SVG      | <-- events, replies ---- |  kafka  (KRaft, 1 broker) |
   +--------------------+                          |  44 topics, volume        |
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

Planned additions (not in the picture above, decided later): `command-center` on `busnet`, controlling agents and settings through Kafka; `agents-companion` on `busnet`, reading `agent.heartbeat` and `job.events`. The db-companion (pgAdmin, port 8082) is built and runs on `dbnet`, reading the database through the read-only role `companion_ro`. The three companions (Kafka UI, agents, db) only observe; control exists only in the command-center (D23, D24).

Rule of the picture: there is no arrow from web or agents to db. The only way to the database is a Kafka message to store. In the current build web, store, db, db-companion, kafka, kafka-companion and topics exist (agents and migrate do not). web talks to store over Kafka only when `KAFKA_BROKERS` is set; it has no database credentials.

## Networks and ports {#ports}

### Networks {#networks}

| Network | Members | Properties |
|---|---|---|
| `busnet` | web, agents, store, kafka, kafka-companion, topics | Docker `internal: true`: no route to the outside, no published ports. Kafka is reachable only here, as `kafka:9092`. |
| `uinet` | web, kafka-companion, db-companion (planned: command-center, agents-companion) | Ordinary bridge. It exists because ports cannot be published from an internal network; it carries only the host-facing ports. |
| `dbnet` | store, db, db-companion (planned: migrate) | Docker `internal: true`. Web, agents, kafka and the other companions are not on it. The db-companion is the only member besides the store pair, and reads only (D23). |
| `internet` (built, 0.6) | agents | An ordinary bridge with a route to the outside: the only container with outbound access (the Gemini API). Nothing is published on it. In Kubernetes there is no NetworkPolicy for egress yet, so the pod can reach the cluster's outside by default (open, Q24). |
| `hostnet` (debug only) | kafka | Added by `docker-compose.debug.yml` to publish 9094. |

### Ports {#ports-table}

All host ports bind to 127.0.0.1 only (D11). Port 8080 is intentionally not used on the host because other tools on the same machine use it (D20). The command-center and the agents-companion have **proposed** ports only; they are not reserved and are fixed when each container is built.

| Service | Container port | Docker host port | Kubernetes |
|---|---|---|---|
| web | 8080 | `127.0.0.1:8086` (`WEB_PORT` overrides) | Service NodePort 31086; `make web` forwards to 127.0.0.1:8086 |
| kafka-companion | 8080 | `127.0.0.1:8081` | NodePort 31081; `make ui` forwards to 127.0.0.1:8081 |
| kafka, internal listener | 9092 | not published | ClusterIP None (headless), `kafka:9092` |
| kafka, debug listener | 9094 | `127.0.0.1:9094` with the debug override | `make debug` port-forwards `pod/kafka-0` to 127.0.0.1:9094 |
| kafka, controller | 9093 | not published | not exposed |
| command-center (proposed) | 8080 | `127.0.0.1:8087` | NodePort 31087 |
| db-companion | 8080 | `127.0.0.1:8082` (`DB_COMPANION_PORT` overrides) | NodePort 31082; `make db-ui` forwards to 127.0.0.1:8082 |
| db | 5432 | not published | headless Service `db`; `make db-psql` for a shell |
| agents-companion (proposed) | tool-specific | `127.0.0.1:8083` | NodePort 31083 |

The Docker stack and `make web` share host port 8086: stop one before using the other, or set `WEB_PORT`. On kind, `localhost:31086` does not work (kind publishes a fixed set of ports); use a node IP or `make web`.

## Images and build {#images}

D13: one Dockerfile per binary, next to the code it builds. D14: Kafka images are thin layers over upstream. Images are built locally and tagged `0.1`; there is no registry.

| Image | Dockerfile | Base | Size | Notes |
|---|---|---|---|---|
| `chronomap-web:0.7` | `cmd/web/Dockerfile` | build `golang:1.23-alpine`, run `gcr.io/distroless/static-debian12:nonroot` | 11 MB | Static binary, user `nonroot`. Build context is the repository root (needs `go.mod`, `internal/`, `data/`). |
| `timeline-kafka:0.1` | `kafka/Dockerfile` | `apache/kafka:3.8.0` (build arg `KAFKA_VERSION`) | 382 MB | KRaft roles, listeners, limits, retention baked in. Reused by the topics job. |
| `timeline-kafka-companion:0.1` | `kafka/companion/Dockerfile` | `provectuslabs/kafka-ui:v0.7.2` (build arg `KAFKA_UI_VERSION`) | 291 MB | Cluster name and `DYNAMIC_CONFIG_ENABLED=false` baked in. |
| `chronomap-store:0.7` | `cmd/store/Dockerfile` | same pattern as web | | Built for Compose; not yet built or loaded for Kubernetes. The `migrate` and `topics` subcommands are planned. |
| `timeline-db-companion:0.1` | `db/companion/Dockerfile` | `dpage/pgadmin4:9.15` (build arg `PGADMIN_VERSION`) | | Built. pgAdmin 4 with the database pre-registered; logins come from secret files. |
| `postgis/postgis:16-3.4` | none (upstream, not rebuilt) | | | Used by `db`. |
| `chronomap-agents` (planned) | `cmd/agents/Dockerfile` | same pattern as web | | |
| `chronomap-command-center`, the agents-companion image (planned) | not decided | not decided | | Technology and packaging are decided later (Q23, Q24); D14 (thin images over upstream) applies if an off-the-shelf tool is chosen. |

Build commands: `docker compose build` in `deployments/docker`; `make image CONTEXT=<ctx>` in `deployments/k8s` (builds the web and Kafka images, and loads them with `kind load` for `kind-*` contexts) and `make db-image` (the pgAdmin image); `make -C kafka build|broker|companion|load|images`.

The `.dockerignore` excludes `bin/` and `*.test`.

## Run-time hardening {#hardening}

P11. What the built containers already do:

| Measure | web | store | kafka | kafka-companion | db | db-companion |
|---|---|---|---|---|---|---|
| Non-root user | 65532 | 65532 (distroless nonroot) | 1000 | 1000 | 999 (Kubernetes) | 5050 (Kubernetes) |
| Read-only root file system | yes | Compose yes | no (writes the log volume) | no | no | no |
| `cap_drop: ALL` / `capabilities.drop: [ALL]` | yes | Compose yes | Kubernetes yes | Kubernetes yes | Kubernetes yes | yes (Compose adds `NET_BIND_SERVICE`) |
| `no-new-privileges` | Compose yes | Compose yes | no | no | no | Compose yes |
| `seccompProfile: RuntimeDefault` | Kubernetes yes | no manifest | Kubernetes yes | Kubernetes yes | Kubernetes yes | Kubernetes yes |
| Resource limits | memory 256 Mi (Kubernetes) | none | memory 1536 Mi | memory 768 Mi | memory 1 Gi (Kubernetes) | memory 768 Mi (Kubernetes) |
| Health check | `web -healthcheck` (Compose), `/healthz` probes (Kubernetes) | `store -healthcheck` (Compose) | `nc -z` (Compose), `kafka-broker-api-versions.sh` (Kubernetes) | `/actuator/health` readiness (Kubernetes) | `pg_isready` | `/misc/ping` |
| Restart policy | `unless-stopped` | `unless-stopped` | `unless-stopped` | `unless-stopped` | `unless-stopped` | `unless-stopped` |

## Docker Compose {#compose}

Directory `deployments/docker`: `docker-compose.yml`, `docker-compose.debug.yml`, `Makefile`. Project name `timeline`.

| Make target | Effect |
|---|---|
| `make up` | Start kafka, wait until healthy, run topics, start Kafka UI. (Store and web are started with `docker compose up -d --build store web`.) |
| `make topics` | Run the topics job again (idempotent). |
| `make debug` | As `up`, but publish Kafka on 127.0.0.1:9094. |
| `make down` | Stop the containers, keep the volume. |
| `make logs`, `make ui-logs`, `make ps` | Inspect. |
| `make reset` | Stop and **delete** the `kafkadata` volume. |
| `make secrets` | Generate the database passwords and the pgAdmin login once in `deployments/docker/secrets` (git-ignored). |
| `make db` | Run `secrets`, then start the database and the pgAdmin companion (http://127.0.0.1:8082). |
| `make db-psql` | `psql` as the owner inside the db container. |
| `make db-migrate` | Apply `migrations/0002_manual_edit.sql` and `0003_conversations.sql` to an **existing** database (0.5 and 0.6; safe to repeat). A new volume gets them from the init scripts ([db](db#migration-0002), [db](db#migration-0003)). |
| `make gemini-key KEY=...` | Write the Gemini API key to `deployments/docker/secrets/gemini_api_key` (git-ignored; `make secrets` creates an empty file so that the mount works). |
| `make agents` | Run `secrets`, then build and recreate the agents container (needed after a new key). |
| `make db-reset` | Stop db and companion and **delete** `pgdata` and `pgadmindata`; schema and mock data are applied again on the next `make db`. |

Current services: `kafka` (healthcheck, volume `kafkadata`), `topics` (one-shot, depends on kafka healthy, bind-mounts `kafka/create-topics.sh`), `kafka-companion`, `db` (volume `pgdata`, init scripts, healthcheck), `db-companion` (volume `pgadmindata`), `store` (busnet and dbnet, secret `db_store_password`, read-only root, healthcheck), `web` (starts after store; `KAFKA_BROKERS` from `WEB_KAFKA_BROKERS`, default `kafka:9092`), `agents` (since 0.6: busnet and internet, secret `gemini_api_key`, read-only root, health check by the binary; `LLM_MODEL`, `LLM_BASE_URL`, `LLM_TEMPERATURE`, `MAX_TOKENS_PER_DAY` and `AGENT_TYPES` can be set in the environment of `docker compose`). Planned services (migrate, the command-center, the agents-companion and the `internet` network) are specified in [the target compose additions](building-blocks#compose-target). Start order today: kafka and db healthy, then store, then web; `topics` is run by `make up`. Target: kafka and db healthy, then topics and migrate complete, then store, then web and agents.

### Target additions {#compose-target}

The file below is the original sketch. `db`, `store`, `db-companion`, `dbnet`, `agents`, `internet` and the secrets are already built in `deployments/docker/docker-compose.yml`, which is the real definition (the sketch's `agents` differs: the real one has no `AGENT_CONCURRENCY`, `SCHEDULER`, `ALLOWED_DOMAINS` or `CONTACT_EMAIL` yet, uses a Gemini model name and the secret `gemini_api_key`); `migrate` is still to be added. Secrets (LLM key, database password) come from Docker secrets or an env file that is not committed; only store sees the database password and only agents see the LLM key.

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
| `web.yaml` | Deployment (`readOnlyRootFilesystem`, non-root 65532) plus NodePort Service 31086. Labelled `timeline/bus-client=true`, ready for when it uses Kafka. It sets no `KAFKA_BROKERS`, so on Kubernetes web runs on the mock. |
| `agents.yaml` | Deployment `agents` (0.6; label `timeline/bus-client=true`, no Service, no database access). The key comes from the optional Secret `gemini-secrets` mounted at `/run/secrets` (`make gemini-secret KEY=...`). `make image` builds `chronomap-agents:0.7`. |
| `db/db.yaml` | Headless Service `db` and StatefulSet `db` (PostGIS, volumeClaimTemplate `pgdata` 5 Gi, secrets mounted at `/run/secrets`, init scripts from the ConfigMap `db-initdb`). |
| `db/db-companion.yaml` | pgAdmin Deployment, PVC `pgadmindata`, NodePort Service 31082; labelled `timeline/db-client=true`. |
| `db/networkpolicy.yaml` | `db-clients-only`: only pods labelled `timeline/db-client=true` may reach `db:5432`. |
| `db/kustomization.yaml` | Generates `db-initdb` from the same files as the compose init mounts. |

There is no manifest for the store yet. The `db` directory has its own kustomization and its own make targets.

| Make target | Effect |
|---|---|
| `make image` | Build the web and Kafka images; load into kind when the context is `kind-*`. |
| `make up` | Delete the old topics Job, apply the kustomization, wait for rollouts and the Job, print the topic list. |
| `make web`, `make ui`, `make debug` | Port-forward web (8086), Kafka UI (8081), Kafka debug (9094). |
| `make db-image`, `make db-secrets`, `make db` | Build the pgAdmin image, create the Secrets from the Docker secret files, start the database and pgAdmin. |
| `make db-ui`, `make db-psql` | Port-forward pgAdmin (8082), `psql` in the db pod. |
| `make db-down`, `make db-reset` | Remove db and pgAdmin keeping / deleting their volume claims. |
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
| db-companion | `PGADMIN_DEFAULT_EMAIL`, `PGADMIN_DEFAULT_PASSWORD_FILE`, `PGPASS_FILE` (built); Compose-only: `DB_COMPANION_PORT`. |
| db | `POSTGRES_DB`, `POSTGRES_USER`, `POSTGRES_PASSWORD_FILE` (built). |
| agents-companion (planned) | `KAFKA_BROKERS`, `HTTP_ADDR`, and the channel chosen for Q23. |
| agents | Built (0.6): `KAFKA_BROKERS`, `AGENT_ID`, `AGENT_TYPES`, `HEALTH_ADDR`, `LLM_API_KEY_FILE`, `LLM_MODEL` (default `gemini-3.5-flash-lite`), `LLM_BASE_URL`, `LLM_TEMPERATURE`, `LLM_MAX_OUTPUT_TOKENS`, `MAX_TOKENS_PER_DAY`. Planned: `AGENT_CONCURRENCY`, `SCHEDULER` (on or off), `LLM_PROVIDER`, `ALLOWED_DOMAINS`, `CONTACT_EMAIL`. |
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
  db/companion/     Dockerfile, servers.json (pgAdmin)                built
  deployments/
    docker/         docker-compose.yml, docker-compose.debug.yml, Makefile, db/ (init scripts), secrets/ (git-ignored)
    k8s/            manifests, kustomization.yaml, Makefile, db/ (database and pgAdmin)
  migrations/       0001_init.sql (applied by the db init scripts)    built
  projects/         this specification (src/*.md -> .txt and .html, build.py)
  doc/              technical documentation (Markdown and HTML)      built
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
| 6 | v0.4.0, v0.4.1 | db with PostGIS schema, roles, mock data and the pgAdmin companion (v0.4.0); store, command handlers, outbox, fixed query kinds; web switches from the mock to request/reply with `KAFKA_BROKERS` (v0.4.1) | done in part: no `migrate` job, job projections, lookups, AST compiler or Kubernetes manifest for store |
| 6a | v0.4.2 | Technical documentation in `doc/` (architecture, Kafka messages, data classes, database, web, deployment, development) | done |
| 7 | next | agents: Wikidata path, Resolver, review in the console | planned |
| 8 | later | LLM extraction, full query vocabulary, bucket-ruler gauge, polish, hardening | planned |
| 9 | unscheduled | command-center, the db and agents companions, connections and the connection builder (D22 to D26) | specified, technology open |

The detailed roadmap is in [quality and roadmap](quality-roadmap#roadmap).

## Deployment rules {#deployment}

1. The same image runs on Compose and Kubernetes; only the descriptors differ ([D15](principles-goals#decisions)).
2. Shared settings live in the image; per-deployment values live in the descriptor.
3. Nothing is published except web, Kafka UI and the db-companion, and only on loopback. There is no login (D11); before any non-local deployment add authentication, rate limiting, Kafka ACLs and TLS (Q14).
4. Backups (planned, none exist yet): nightly `pg_dump` of db to a mounted volume; `kafkadata` is included in the volume backup. The Kafka log is not a backup of record but can rebuild projections.
5. After a pull, rebuild what changed and restart (see "Redeploy" above).
