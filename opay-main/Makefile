.PHONY: proto build run tidy k8s-deploy test-integration

PROTOC ?= protoc
K8S_NAMESPACE ?= opay
IMAGE_REGISTRY ?= ghcr.io/jpebuka
IMAGE_REPO ?= opay
IMAGE_TAG ?= $(shell git rev-parse --short HEAD)
IMAGE := $(IMAGE_REGISTRY)/$(IMAGE_REPO):$(IMAGE_TAG)
IMAGE_LATEST := $(IMAGE_REGISTRY)/$(IMAGE_REPO):latest

proto:
	PATH="$(HOME)/go/bin:$$PATH" $(PROTOC) \
		--go_out=. --go_opt=paths=source_relative \
		--go-grpc_out=. --go-grpc_opt=paths=source_relative \
		proto/payment/v1/payment.proto

build:
	go build -o bin/server ./cmd

run:
	go run ./cmd

tidy:
	go mod tidy

# Hits Monnify's real sandbox and Paystack's real API (test-mode secret
# key), not mocks - proof the integrations actually work, not just that
# they satisfy a fake HTTP server. Excluded from `go test ./...` via the
# integration build tag; requires MONNIFY_*/PAYSTACK_* sandbox
# credentials in the environment (see .env.example) or every test in it
# skips itself.
test-integration:
	go test -tags=integration ./internal/client/monnify/... ./internal/client/paystack/... -v

# Deploys to the platform's shared cluster, in this service's own "opay"
# namespace. Requires a filled-in .env (DB_URL + Monnify credentials) for
# the Secret generation step below.
k8s-deploy:
	docker build -t $(IMAGE) -t $(IMAGE_LATEST) .
	docker push $(IMAGE)
	docker push $(IMAGE_LATEST)
	kubectl create secret docker-registry ghcr-pull-secret \
		--docker-server=ghcr.io \
		--docker-username=$(GHCR_ACTOR) \
		--docker-password=$(GHCR_TOKEN) \
		-n $(K8S_NAMESPACE) \
		--dry-run=client -o yaml | kubectl apply -f -
	kubectl apply -f deploy/k8s/configmap.yaml
	kubectl create secret generic opay-env \
		--from-env-file=.env -n $(K8S_NAMESPACE) \
		--dry-run=client -o yaml | kubectl apply -f -
	kubectl apply -f deploy/k8s/deployment.yaml
	kubectl set image deployment/opay opay=$(IMAGE) -n $(K8S_NAMESPACE)
	kubectl apply -f deploy/k8s/service.yaml
	kubectl apply -f deploy/k8s/hpa.yaml
	# 180s, not 60s: chowdeck's CD hit this exact ceiling (see its own
	# Makefile) - every deploy pulls a never-before-seen git-SHA-tagged
	# image from GHCR, and that alone has taken over 60s on its own, well
	# before the container even starts or the readiness probe runs. This
	# deploy also carries a schema migration (see migrations/schema.sql),
	# giving startup even less slack against the old 60s budget.
	kubectl rollout status deployment/opay -n $(K8S_NAMESPACE) --timeout=180s
