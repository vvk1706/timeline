# db-companion: pgAdmin 4 with the timeline database pre-registered (spec db-companion, D14).
# The login and the database password are NOT in the image: the deployment passes
# PGADMIN_DEFAULT_EMAIL, PGADMIN_DEFAULT_PASSWORD_FILE and PGPASS_FILE (secret files).
# Build: docker compose build db-companion   (context: this directory)
ARG PGADMIN_VERSION=9.15
FROM dpage/pgadmin4:${PGADMIN_VERSION}

ENV PGADMIN_LISTEN_PORT=8080 \
    PGADMIN_DISABLE_POSTFIX=1 \
    PGADMIN_CONFIG_SERVER_MODE=True \
    PGADMIN_CONFIG_MASTER_PASSWORD_REQUIRED=False \
    PGADMIN_CONFIG_UPGRADE_CHECK_ENABLED=False

COPY --chown=5050:0 servers.json /pgadmin4/servers.json
