COMPOSE = docker compose

.PHONY: up down topics debug logs ui-logs ps reset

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
