[private]
help:
    @just --list

build:
    chronic docker compose build

up: build && test
    docker compose up -d --force-recreate --wait

test:
    chronic bats tests/

alias restart := up

logs:
    docker logs -f system-stats-api

down:
    docker compose down
