# Kafka companion: Kafka UI (Provectus) with the cluster name and read-only
# configuration baked in. The bootstrap server is set by the deployment
# (KAFKA_CLUSTERS_0_BOOTSTRAPSERVERS).
# Build: make -C kafka build   (context: this directory)
ARG KAFKA_UI_VERSION=v0.7.2
FROM provectuslabs/kafka-ui:${KAFKA_UI_VERSION}

ENV KAFKA_CLUSTERS_0_NAME=timeline \
    DYNAMIC_CONFIG_ENABLED=false
