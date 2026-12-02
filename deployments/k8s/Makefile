# Kubernetes counterpart of deployments/docker/Makefile. Run from this directory:
#   make image | up | topics | debug | ui | web | down | logs | ps | reset
# Your kubeconfig may contain remote clusters, so the context is explicit.
# Default is the local OrbStack cluster; override with CONTEXT=<name>.
CONTEXT ?= orbstack
NS      = timeline
KUBECTL = kubectl --context $(CONTEXT)
RENDER  = $(KUBECTL) kustomize --load-restrictor LoadRestrictionsNone .
# kind cluster name = context name without the "kind-" prefix (kind-mk -> mk)
KIND_CLUSTER ?= $(patsubst kind-%,%,$(CONTEXT))
WEB_IMAGE    ?= chronomap-web:0.1

.PHONY: up topics debug ui web image down logs ps reset render

render:        ## print the manifests that would be applied
	@$(RENDER)

image:         ## build the web and Kafka images (loaded into the cluster only for kind-* contexts)
	docker build -f ../../cmd/web/Dockerfile -t $(WEB_IMAGE) ../..
	$(MAKE) -C ../../kafka build
	@case "$(CONTEXT)" in kind-*) kind load docker-image $(WEB_IMAGE) timeline-kafka:0.1 timeline-kafka-companion:0.1 --name $(KIND_CLUSTER);; *) echo "context $(CONTEXT) shares the local image store, no load needed";; esac

up:            ## start Kafka, create topics, start Kafka UI and web (run "make image" first: builds and loads web + Kafka images)
	-$(KUBECTL) -n $(NS) delete job topics --ignore-not-found
	$(RENDER) | $(KUBECTL) apply -f -
	$(KUBECTL) -n $(NS) rollout status statefulset/kafka --timeout=240s
	$(KUBECTL) -n $(NS) rollout status deployment/kafka-companion --timeout=240s
	$(KUBECTL) -n $(NS) rollout status deployment/web --timeout=240s
	$(KUBECTL) -n $(NS) wait --for=condition=complete job/topics --timeout=240s
	$(KUBECTL) -n $(NS) logs job/topics | tail -n 40

topics: up     ## (re)create topics; idempotent

debug:         ## forward Kafka to 127.0.0.1:9094 (Ctrl-C to stop)
	$(KUBECTL) -n $(NS) port-forward --address 127.0.0.1 pod/kafka-0 9094:9094

ui:            ## forward Kafka UI to http://127.0.0.1:8081 (Ctrl-C to stop)
	$(KUBECTL) -n $(NS) port-forward --address 127.0.0.1 svc/kafka-companion 8081:8080

web:           ## forward web to http://127.0.0.1:8086 (Ctrl-C to stop)
	$(KUBECTL) -n $(NS) port-forward --address 127.0.0.1 svc/web 8086:8080

down:          ## remove Kafka, Kafka UI, web and the Job, keep the data (PVC)
	$(KUBECTL) -n $(NS) delete deployment/kafka-companion service/kafka-companion deployment/web service/web statefulset/kafka service/kafka networkpolicy/kafka-bus-only job/topics --ignore-not-found

logs:
	$(KUBECTL) -n $(NS) logs -f statefulset/kafka

ps:
	$(KUBECTL) -n $(NS) get statefulset,deployment,pod,job,pvc

reset:         ## remove everything INCLUDING the kafkadata volume
	$(KUBECTL) delete namespace $(NS) --ignore-not-found
