COMPOSE = docker compose

.PHONY: up down topics debug logs ui-logs ps reset secrets gemini-key agents db db-psql db-migrate db-reset

up:            ## start Kafka, create topics, start Kafka UI (http://127.0.0.1:8081)
	$(COMPOSE) up -d --wait kafka
	$(COMPOSE) run --rm topics
	$(COMPOSE) up -d kafka-companion

topics:        ## (re)create topics; idempotent
	$(COMPOSE) run --rm topics

debug:         ## start with Kafka published on 127.0.0.1:9094
	$(COMPOSE) -f docker-compose.yml -f docker-compose.debug.yml up -d --wait kafka
	$(COMPOSE) -f docker-compose.yml -f docker-compose.debug.yml run --rm topics
	$(COMPOSE) -f docker-compose.yml -f docker-compose.debug.yml up -d kafka-companion

down:          ## stop containers, keep data
	$(COMPOSE) down

logs:
	$(COMPOSE) logs -f kafka

ui-logs:       ## follow Kafka UI logs
	$(COMPOSE) logs -f kafka-companion

ps:
	$(COMPOSE) ps

reset:         ## stop and DELETE the kafkadata volume
	$(COMPOSE) down -v

secrets:       ## generate local passwords once (deployments/docker/secrets, git-ignored)
	@mkdir -p secrets && cd secrets && \
	for f in db_password db_store_password db_companion_password pgadmin_password; do \
	  [ -s $$f ] || { head -c 18 /dev/urandom | base64 | tr -d '/+=\n' > $$f; }; done && \
	printf 'db:5432:chronomap:companion_ro:%s\n' "$$(cat db_companion_password)" > db_companion_pgpass && \
	[ -e gemini_api_key ] || : > gemini_api_key && \
	chmod 644 * && echo "secrets ready (pgAdmin login: admin@example.org / secrets/pgadmin_password)"

gemini-key:    ## store the Gemini API key for the agents: make gemini-key KEY=...   (file only, never in the environment)
	@test -n "$(KEY)" || { echo "usage: make gemini-key KEY=<your Gemini API key>"; exit 2; }
	@mkdir -p secrets && umask 077 && printf '%s' "$(KEY)" > secrets/gemini_api_key && chmod 644 secrets/gemini_api_key && echo "key stored in secrets/gemini_api_key; run: make agents"

agents: secrets ## build and (re)start the agents container
	$(COMPOSE) up -d --build --force-recreate agents

db: secrets    ## start the database and the pgAdmin companion (http://127.0.0.1:8082)
	$(COMPOSE) up -d --build --wait db db-companion

db-psql:       ## psql as the owner inside the db container
	$(COMPOSE) exec db psql -U chronomap chronomap

db-migrate:    ## apply migrations 0002..0008 to an EXISTING database (idempotent)
	$(COMPOSE) exec -T db psql -U chronomap -v ON_ERROR_STOP=1 chronomap < ../../migrations/0002_manual_edit.sql
	$(COMPOSE) exec -T db psql -U chronomap -v ON_ERROR_STOP=1 chronomap < ../../migrations/0003_conversations.sql
	$(COMPOSE) exec -T db psql -U chronomap -v ON_ERROR_STOP=1 chronomap < ../../migrations/0004_dialog_complete.sql
	$(COMPOSE) exec -T db psql -U chronomap -v ON_ERROR_STOP=1 chronomap < ../../migrations/0005_duplicate_candidates.sql
	$(COMPOSE) exec -T db psql -U chronomap -v ON_ERROR_STOP=1 chronomap < ../../migrations/0006_connection_categories.sql
	$(COMPOSE) exec -T db psql -U chronomap -v ON_ERROR_STOP=1 chronomap < ../../migrations/0007_duplicate_connections.sql
	$(COMPOSE) exec -T db psql -U chronomap -v ON_ERROR_STOP=1 chronomap < ../../migrations/0008_snapshots.sql

db-reset:      ## stop db + companion and DELETE pgdata/pgadmindata (schema and mock data are re-applied on next `make db`)
	$(COMPOSE) rm -sf db-companion db
	docker volume rm -f timeline_pgdata timeline_pgadmindata
