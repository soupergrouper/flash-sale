SHELL := /bin/sh

up:
	docker compose up redis postgres -d --wait --force-recreate
.PHONY: up

down:
	docker compose down redis postgres migration -v --remove-orphans
.PHONY: down

build-test:
	docker compose build test
.PHONY: build-test

run-test:
	docker compose run --rm test
.PHONY: run-test

test:
	( $(MAKE) up && $(MAKE) build-test && $(MAKE) run-test ); \
	STATUS=$$?; \
	$(MAKE) down; \
	exit $$STATUS
.PHONY: test

run-all:
	docker compose build flashsale
	(docker compose up redis postgres flashsale -d --wait --force-recreate); \
	STATUS=$$?; \
	docker compose up redis postgres flashsale -d --wait --force-recreate; \
	exit $$STATUS
.PHONY: run-all

down-all:
	@docker compose down --remove-orphans > /dev/null 2>&1
.PHONY: down-all

e2e:
	docker compose build e2e
	( $(MAKE) run-all && docker compose run --rm e2e); \
	STATUS=$$?; \
	docker compose down --remove-orphans; \
	exit $$STATUS
.PHONY: e2e

build-load:
	docker compose build load
.PHONY: build-load

run-load:
	RPS=${RPS} TIMEOUT_SEC=${TIMEOUT_SEC} docker compose run --rm load
.PHONY: run-load

load:
	( $(MAKE) build-load && $(MAKE) run-all && $(MAKE) run-load ); \
	STATUS=$$?; \
	$(MAKE) down-all; \
	exit $$STATUS
.PHONY: load