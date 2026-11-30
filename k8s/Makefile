# Kubernetes counterpart of docker/Makefile. Run from this directory:
#   make up | topics | debug | down | logs | ps | reset
# Your kubeconfig may contain remote clusters, so the context is explicit.
# Default is the local OrbStack cluster; override with CONTEXT=<name>.
CONTEXT ?= orbstack
NS      = timeline
KUBECTL = kubectl --context $(CONTEXT)
RENDER  = $(KUBECTL) kustomize --load-restrictor LoadRestrictionsNone .

.PHONY: up topics debug down logs ps reset render

render:        ## print the manifests that would be applied
	@$(RENDER)

up:            ## start Kafka and create topics
	-$(KUBECTL) -n $(NS) delete job topics --ignore-not-found
	$(RENDER) | $(KUBECTL) apply -f -
	$(KUBECTL) -n $(NS) rollout status statefulset/kafka --timeout=240s
	$(KUBECTL) -n $(NS) wait --for=condition=complete job/topics --timeout=240s
	$(KUBECTL) -n $(NS) logs job/topics | tail -n 40

topics: up     ## (re)create topics; idempotent

debug:         ## forward Kafka to 127.0.0.1:9094 (Ctrl-C to stop)
	$(KUBECTL) -n $(NS) port-forward --address 127.0.0.1 pod/kafka-0 9094:9094

down:          ## remove Kafka and the Job, keep the data (PVC)
	$(KUBECTL) -n $(NS) delete statefulset/kafka service/kafka networkpolicy/kafka-bus-only job/topics --ignore-not-found

logs:
	$(KUBECTL) -n $(NS) logs -f statefulset/kafka

ps:
	$(KUBECTL) -n $(NS) get statefulset,pod,job,pvc

reset:         ## remove everything INCLUDING the kafkadata volume
	$(KUBECTL) delete namespace $(NS) --ignore-not-found
