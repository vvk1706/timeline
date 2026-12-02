# Build the Kafka images. Run from this directory:
#   make build | broker | companion | load | images
# Tags are shared with deployments/docker and deployments/k8s.
TAG             ?= 0.1
KAFKA_VERSION   ?= 3.8.0
KAFKA_UI_VERSION ?= v0.7.2
BROKER_IMAGE    ?= timeline-kafka:$(TAG)
COMPANION_IMAGE ?= timeline-kafka-companion:$(TAG)
# kind cluster name for "make load" (default: the local OrbStack context)
KIND_CLUSTER    ?= orbstack

.PHONY: build broker companion load images

build: broker companion  ## build both images

broker:        ## Kafka broker image
	docker build --build-arg KAFKA_VERSION=$(KAFKA_VERSION) -t $(BROKER_IMAGE) .

companion:     ## Kafka UI image
	docker build --build-arg KAFKA_UI_VERSION=$(KAFKA_UI_VERSION) -t $(COMPANION_IMAGE) companion

load: build    ## load both images into the kind cluster
	kind load docker-image $(BROKER_IMAGE) $(COMPANION_IMAGE) --name $(KIND_CLUSTER)

images:        ## print the image tags
	@echo $(BROKER_IMAGE) $(COMPANION_IMAGE)
