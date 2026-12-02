# Kafka broker image: single node, KRaft (no ZooKeeper). Holds the settings that
# are the same in every deployment; docker compose and Kubernetes add only what
# differs (KAFKA_ADVERTISED_LISTENERS, KAFKA_CONTROLLER_QUORUM_VOTERS).
# Build: make -C kafka build   (context: this directory)
ARG KAFKA_VERSION=3.8.0
FROM apache/kafka:${KAFKA_VERSION}

ENV KAFKA_NODE_ID=1 \
    KAFKA_PROCESS_ROLES=broker,controller \
    KAFKA_LISTENERS=INTERNAL://:9092,CONTROLLER://:9093,EXTERNAL://:9094 \
    KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=INTERNAL:PLAINTEXT,CONTROLLER:PLAINTEXT,EXTERNAL:PLAINTEXT \
    KAFKA_INTER_BROKER_LISTENER_NAME=INTERNAL \
    KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER \
    KAFKA_LOG_DIRS=/var/lib/kafka/data \
    KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=1 \
    KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR=1 \
    KAFKA_TRANSACTION_STATE_LOG_MIN_ISR=1 \
    KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS=0 \
    KAFKA_MESSAGE_MAX_BYTES=1048576 \
    KAFKA_REPLICA_FETCH_MAX_BYTES=1048576 \
    KAFKA_LOG_RETENTION_HOURS=720 \
    KAFKA_AUTO_CREATE_TOPICS_ENABLE=false \
    KAFKA_NUM_PARTITIONS=6

# The topics job reuses this image and mounts the script (compose: bind mount,
# Kubernetes: ConfigMap "create-topics"), so it stays editable without a rebuild.
