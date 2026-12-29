CONTAINER_NAME=split-the-bill-postgres-db
BACKUP_DIR=./storage/database/backups

# Get the current date and time in a format suitable for a filename
DATE := $(shell date +%Y%m%d%H%M%S)
# Set the backup file name
BACKUP_NAME := db-backup-$(DATE)

# Load environment variables from .env file
ifneq (,$(wildcard .env))
	include .env
	export $(shell sed 's/=.*//' .env)
endif

# Full backup (schema + data) in the compressed custom format of pg_dump, streamed directly to the host.
# The backup contains personal data and password hashes: it is only readable by the owner, copy it to a safe place.
.PHONY: backup-db
backup-db:
	@mkdir -p $(BACKUP_DIR)
	@docker exec $(CONTAINER_NAME) pg_dump -U $(DB_USER) -d $(DB_NAME) -Fc > $(BACKUP_DIR)/$(BACKUP_NAME).dump \
		|| (rm -f $(BACKUP_DIR)/$(BACKUP_NAME).dump; echo "Backup failed"; exit 1)
	@chmod 600 $(BACKUP_DIR)/$(BACKUP_NAME).dump
	@echo "Backup saved to $(BACKUP_DIR)/$(BACKUP_NAME).dump"

# Replace the content of the database with a backup. All or nothing: if the restore fails, the database is unchanged.
# Supports .dump files (backup-db) and plain .sql files (older backups).
.PHONY: load-backup
load-backup:
	@if [ -z "$(file)" ]; then \
		echo "Please provide a backup file using 'make load-backup file=<backup_file>'"; \
		exit 1; \
	fi
	@if [ ! -f "$(file)" ]; then echo "Backup file $(file) not found"; exit 1; fi
	@case "$(file)" in \
		*.sql) docker exec -i $(CONTAINER_NAME) psql -U $(DB_USER) -d $(DB_NAME) -v ON_ERROR_STOP=1 --single-transaction -q < $(file) ;; \
		*) docker exec -i $(CONTAINER_NAME) pg_restore -U $(DB_USER) -d $(DB_NAME) --clean --if-exists --single-transaction --no-owner < $(file) ;; \
	esac || (echo "Restore failed, the database is unchanged"; exit 1)
	@echo "Backup $(file) restored"

# Open Postgres Docker container shell
docker-db-shell:
	@docker exec -it $(CONTAINER_NAME) bash

run:
	@make swag
	@make build
	@./split-the-bill-server

build:
	@go build

watch:
	@reflex -s -r '\.go$$' -R 'docs.go' make run

swag:
	@swag init && swag fmt

clean:
	@rm split-the-bill-server

test-all:
	@go test --cover ./...

start-db:
	@docker compose up --no-attach pgadmin

seed-db:
	@docker exec split-the-bill-server sh -c "go run script/db_seed.go"

stop-db:
	@docker compose down

reset-db:
	@docker compose down -v