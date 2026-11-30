COMPOSE = docker compose

.PHONY: up down topics debug logs ps reset

up:            ## start Kafka and create topics
	$(COMPOSE) up -d --wait kafka
	$(COMPOSE) run --rm topics

topics:        ## (re)create topics; idempotent
	$(COMPOSE) run --rm topics

debug:         ## start with Kafka published on 127.0.0.1:9094
	$(COMPOSE) -f docker-compose.yml -f docker-compose.debug.yml up -d --wait kafka
	$(COMPOSE) -f docker-compose.yml -f docker-compose.debug.yml run --rm topics

down:          ## stop containers, keep data
	$(COMPOSE) down

logs:
	$(COMPOSE) logs -f kafka

ps:
	$(COMPOSE) ps

reset:         ## stop and DELETE the kafkadata volume
	$(COMPOSE) down -v
