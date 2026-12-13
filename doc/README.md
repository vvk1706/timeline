# Chronomap documentation

Documentation of the current state of the application (repository `timeline`, Go module `chronomap`,
HEAD `e289830`, release v0.4.1). It describes what the code does today. Parts that are specified
but not yet implemented are marked **planned**.

| Document | Content |
|---|---|
| [Overview](overview.md) | What the application is, what is built and what is not, repository layout, technology |
| [Architecture](architecture.md) | Architecture diagram, containers, networks, Go packages, request flows, design rules |
| [Kafka messages](kafka-messages.md) | Envelope, topics, keys, every message type with payload, validation, results, retry and dead letters |
| [Data classes](data-classes.md) | Every Go data type: domain model, bus payloads, view rows, and how they map to each other |
| [Database](database.md) | PostgreSQL/PostGIS schema, enums, time buckets, bookkeeping tables, roles, mock data |
| [Web application](web.md) | HTTP routes, query parameters, pages, caching, front-end scripts, security headers |
| [Deployment and operations](deployment.md) | Docker Compose stack, Kubernetes manifests, configuration, secrets, health checks |
| [Development and status](development.md) | Build, run, test, implementation status, known gaps and observations |

## Formats

Every document exists twice, from one source:

* `doc/*.md` - Markdown. Diagrams are Mermaid code blocks, which GitHub and Bob render natively.
* `doc/html/*.html` - standalone HTML pages with the diagrams pre-rendered as inline SVG. They need no
  JavaScript and no network; open `doc/html/index.html` in a browser.

`doc/build.py` generates the HTML from the Markdown. Edit the Markdown only, then run
`python3 doc/build.py` (see [Development and status](development.md#rebuilding-this-documentation)).

## Reading order

1. [Overview](overview.md), then [Architecture](architecture.md) for the big picture.
2. [Kafka messages](kafka-messages.md) and [Data classes](data-classes.md) for the contracts between the containers.
3. [Database](database.md) for what the store persists.
4. [Deployment and operations](deployment.md) and [Development and status](development.md) to run and extend it.

The original design specification lives in `projects/` (hub: `projects/specifications.html`). Identifiers such
as `G12`, `D22` or "event-driven design, 5" in code comments refer to it.
