# Kubernetes counterpart of deployments/docker/Makefile. Run from this directory:
#   make image | up | topics | debug | ui | web | down | logs | ps | reset | gemini-secret
#   make db-image | db-secrets | db | db-ui | db-psql | db-down | db-reset   (database + pgAdmin)
# Your kubeconfig may contain remote clusters, so the context is explicit.
# Default is the local OrbStack cluster; override with CONTEXT=<name>.
CONTEXT ?= orbstack
NS      = timeline
KUBECTL = kubectl --context $(CONTEXT)
RENDER  = $(KUBECTL) kustomize --load-restrictor LoadRestrictionsNone .
# kind cluster name = context name without the "kind-" prefix (kind-mk -> mk)
KIND_CLUSTER ?= $(patsubst kind-%,%,$(CONTEXT))
WEB_IMAGE    ?= chronomap-web:0.7
STORE_IMAGE  ?= chronomap-store:0.7
CC_IMAGE     ?= chronomap-command-center:0.7
AGENTS_IMAGE ?= chronomap-agents:0.7
DB_IMAGE     ?= timeline-db-companion:0.1
DB_RENDER    = $(KUBECTL) kustomize --load-restrictor LoadRestrictionsNone db

.PHONY: up topics debug ui web command-center gemini-secret image down logs ps reset render db-image db-secrets db db-migrate db-ui db-psql db-down db-reset

render:        ## print the manifests that would be applied
	@$(RENDER)

image:         ## build the web, store, agents, command-center and Kafka images (loaded into the cluster only for kind-* contexts)
	docker build -f ../../cmd/web/Dockerfile -t $(WEB_IMAGE) ../..
	docker build -f ../../cmd/store/Dockerfile -t $(STORE_IMAGE) ../..
	docker build -f ../../cmd/agents/Dockerfile -t $(AGENTS_IMAGE) ../..
	docker build -f ../../cmd/command-center/Dockerfile -t $(CC_IMAGE) ../..
	$(MAKE) -C ../../kafka build
	@case "$(CONTEXT)" in kind-*) kind load docker-image $(WEB_IMAGE) $(STORE_IMAGE) $(AGENTS_IMAGE) $(CC_IMAGE) timeline-kafka:0.1 timeline-kafka-companion:0.1 --name $(KIND_CLUSTER);; *) echo "context $(CONTEXT) shares the local image store, no load needed";; esac

up:            ## start Kafka, create topics, start Kafka UI, store, web and command-center (run "make db" and "make image" first)
	-$(KUBECTL) -n $(NS) delete job topics --ignore-not-found
	$(RENDER) | $(KUBECTL) apply -f -
	$(KUBECTL) -n $(NS) rollout status statefulset/kafka --timeout=240s
	$(KUBECTL) -n $(NS) rollout status deployment/kafka-companion --timeout=240s
	$(KUBECTL) -n $(NS) rollout status deployment/store --timeout=240s
	$(KUBECTL) -n $(NS) rollout status deployment/web --timeout=240s
	$(KUBECTL) -n $(NS) rollout status deployment/agents --timeout=240s
	$(KUBECTL) -n $(NS) rollout status deployment/command-center --timeout=240s
	$(KUBECTL) -n $(NS) wait --for=condition=complete job/topics --timeout=240s
	$(KUBECTL) -n $(NS) logs job/topics | tail -n 40

topics: up     ## (re)create topics; idempotent

debug:         ## forward Kafka to 127.0.0.1:9094 (Ctrl-C to stop)
	$(KUBECTL) -n $(NS) port-forward --address 127.0.0.1 pod/kafka-0 9094:9094

ui:            ## forward Kafka UI to http://127.0.0.1:8081 (Ctrl-C to stop)
	$(KUBECTL) -n $(NS) port-forward --address 127.0.0.1 svc/kafka-companion 8081:8080

web:           ## forward web to http://127.0.0.1:8086 (Ctrl-C to stop)
	$(KUBECTL) -n $(NS) port-forward --address 127.0.0.1 svc/web 8086:8080

gemini-secret: ## store the Gemini API key for the agents as a Secret: make gemini-secret KEY=...; then restart the pod
	@test -n "$(KEY)" || { echo "usage: make gemini-secret KEY=<your Gemini API key>"; exit 2; }
	$(KUBECTL) apply -f namespace.yaml
	@printf '%s' "$(KEY)" | $(KUBECTL) -n $(NS) create secret generic gemini-secrets --from-file=gemini_api_key=/dev/stdin --dry-run=client -o yaml | $(KUBECTL) apply -f -
	$(KUBECTL) -n $(NS) rollout restart deployment/agents

command-center: ## forward command-center to http://127.0.0.1:8087 (Ctrl-C to stop)
	$(KUBECTL) -n $(NS) port-forward --address 127.0.0.1 svc/command-center 8087:8080

down:          ## remove Kafka, Kafka UI, store, web, command-center and the Job, keep the data (PVC)
	$(KUBECTL) -n $(NS) delete deployment/kafka-companion service/kafka-companion deployment/store deployment/agents deployment/web service/web deployment/command-center service/command-center statefulset/kafka service/kafka networkpolicy/kafka-bus-only job/topics --ignore-not-found

logs:
	$(KUBECTL) -n $(NS) logs -f statefulset/kafka

ps:
	$(KUBECTL) -n $(NS) get statefulset,deployment,pod,job,pvc

reset:         ## remove everything INCLUDING the kafkadata volume
	$(KUBECTL) delete namespace $(NS) --ignore-not-found

# ---- database (PostGIS) and db-companion (pgAdmin), same layout as deployments/docker ----

db-image:      ## build the pgAdmin companion image (loaded into the cluster only for kind-* contexts)
	docker build -t $(DB_IMAGE) ../../db/companion
	@case "$(CONTEXT)" in kind-*) kind load docker-image $(DB_IMAGE) --name $(KIND_CLUSTER);; *) echo "context $(CONTEXT) shares the local image store, no load needed";; esac

db-secrets:    ## create the cluster Secrets from deployments/docker/secrets (same passwords as docker compose)
	$(MAKE) -C ../docker secrets
	$(KUBECTL) apply -f namespace.yaml
	$(KUBECTL) -n $(NS) create secret generic db-secrets \
	  --from-file=db_password=../docker/secrets/db_password \
	  --from-file=db_store_password=../docker/secrets/db_store_password \
	  --from-file=db_companion_password=../docker/secrets/db_companion_password \
	  --dry-run=client -o yaml | $(KUBECTL) apply -f -
	$(KUBECTL) -n $(NS) create secret generic db-companion-secrets \
	  --from-file=pgadmin_password=../docker/secrets/pgadmin_password \
	  --from-file=db_companion_pgpass=../docker/secrets/db_companion_pgpass \
	  --dry-run=client -o yaml | $(KUBECTL) apply -f -

db: db-secrets ## start the database and pgAdmin (run "make db-image" first); http://127.0.0.1:8082 via "make db-ui"
	$(DB_RENDER) | $(KUBECTL) apply -f -
	$(KUBECTL) -n $(NS) rollout status statefulset/db --timeout=300s
	$(KUBECTL) -n $(NS) rollout status deployment/db-companion --timeout=300s

db-migrate:    ## apply migrations 0002..0008 to an EXISTING database (idempotent)
	$(KUBECTL) -n $(NS) exec -i statefulset/db -- psql -U chronomap -v ON_ERROR_STOP=1 chronomap < ../../migrations/0002_manual_edit.sql
	$(KUBECTL) -n $(NS) exec -i statefulset/db -- psql -U chronomap -v ON_ERROR_STOP=1 chronomap < ../../migrations/0003_conversations.sql
	$(KUBECTL) -n $(NS) exec -i statefulset/db -- psql -U chronomap -v ON_ERROR_STOP=1 chronomap < ../../migrations/0004_dialog_complete.sql
	$(KUBECTL) -n $(NS) exec -i statefulset/db -- psql -U chronomap -v ON_ERROR_STOP=1 chronomap < ../../migrations/0005_duplicate_candidates.sql
	$(KUBECTL) -n $(NS) exec -i statefulset/db -- psql -U chronomap -v ON_ERROR_STOP=1 chronomap < ../../migrations/0006_connection_categories.sql
	$(KUBECTL) -n $(NS) exec -i statefulset/db -- psql -U chronomap -v ON_ERROR_STOP=1 chronomap < ../../migrations/0007_duplicate_connections.sql
	$(KUBECTL) -n $(NS) exec -i statefulset/db -- psql -U chronomap -v ON_ERROR_STOP=1 chronomap < ../../migrations/0008_snapshots.sql

db-ui:         ## forward pgAdmin to http://127.0.0.1:8082 (Ctrl-C to stop)
	$(KUBECTL) -n $(NS) port-forward --address 127.0.0.1 svc/db-companion 8082:8080

db-psql:       ## psql as the owner inside the db pod
	$(KUBECTL) -n $(NS) exec -it statefulset/db -- psql -U chronomap chronomap

db-down:       ## remove db and pgAdmin, keep the data (PVCs)
	$(KUBECTL) -n $(NS) delete deployment/db-companion service/db-companion statefulset/db service/db networkpolicy/db-clients-only --ignore-not-found

db-reset:      ## remove db and pgAdmin INCLUDING pgdata and pgadmindata (schema and mock data are re-applied on next "make db")
	$(MAKE) db-down
	$(KUBECTL) -n $(NS) delete pvc pgdata-db-0 pgadmindata --ignore-not-found
