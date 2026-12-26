#!/usr/bin/env bash
# One-shot topic creation (spec 4.2). Idempotent: safe to run on every "up".
# Defaults: 6 partitions, replication factor 1, retention 30 days (broker default).
# Later this job moves into the store image ("store topics", spec 14).
set -euo pipefail

BROKERS="${KAFKA_BROKERS:-kafka:9092}"
KT=/opt/kafka/bin/kafka-topics.sh
PARTITIONS=6
RF=1

create() { # create <name> [extra --config k=v ...]
  local name="$1"; shift
  "$KT" --bootstrap-server "$BROKERS" --create --if-not-exists \
    --topic "$name" --partitions "$PARTITIONS" --replication-factor "$RF" "$@"
}

# Commands
for t in jobs.manual jobs.scheduled job.control store.commands doc.fetched cohort.candidates; do
  create "$t"
done

# Events (chat.messages and agent.log, v0.6: the dialog and the agents' log; the store persists both)
for t in job.events cohort.published agent.heartbeat chat.messages agent.log; do
  create "$t"
done
create dictionary.changed --config cleanup.policy=compact   # key = dictionary id

# Request / reply (short-lived: 1 day)
for t in query.requests query.replies lookup.requests lookup.replies; do
  create "$t" --config retention.ms=86400000
done

# Failure handling: retry topics and dead letters for consumed pipeline topics
for t in jobs.manual jobs.scheduled store.commands doc.fetched cohort.candidates chat.messages agent.log; do
  for r in 1m 10m 1h; do
    create "$t.retry.$r"
  done
  create "$t.dlq"
done

echo "Topics ready:"
"$KT" --bootstrap-server "$BROKERS" --list
