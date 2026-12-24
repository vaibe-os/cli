.PHONY: build test test-server up down health-check db-backup deploy

build:
	go build -o bin/vaibe ./cmd

test:
	go test ./...

test-server:
	go test -tags=e2e -count=1 -timeout 180s ./test/e2e

up:
	docker compose up --wait --wait-timeout 120 --build

down:
	docker compose down

health-check:
	@docker compose exec -T server wget -q -O /dev/null http://127.0.0.1:8434/health

db-backup:
	@umask 077 && mkdir -p backups && file=backups/team-$$(date -u +%Y%m%dT%H%M%SZ).dump && docker compose exec -T postgres pg_dump -Fc -U team team > $$file.tmp && mv $$file.tmp $$file

deploy:
	cmp docker-compose.override.yml docker-compose.override.ssl-example.yml
	@if docker compose ps --status running --services | grep -qx postgres; then $(MAKE) db-backup; fi
	$(MAKE) up
	$(MAKE) health-check
