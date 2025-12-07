build:
    chronic docker compose build

up: build
    docker compose up -d --force-recreate --wait

alias restart := up

logs:
    docker logs -f system-stats-api

down:
    docker compose down
