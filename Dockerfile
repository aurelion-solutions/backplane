# The backplane's image: every program of cmd/ as one binary each (DuckDB needs cgo),
# on distroless, nothing else in it. The program a container runs is its
# command: the API by default, or /app/worker, /app/ingester, /app/pdp,
# /app/migrate up, /app/inference-gateway, /app/log-siem-transmitter,
# /app/log-dev-projector.
#
# Settings come from the secret store (AURELION_SECRET_PROVIDER,
# AURELION_SECRETS_FILE); the cartridges are read from
# `cartridges.root` of the settings, /cartridges unless it says otherwise,
# mounted beside the image, not built into it.
FROM golang:1.27 AS build
RUN apt-get update && apt-get install -y --no-install-recommends g++ \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY ops ./ops
RUN set -e; for f in cmd/*/main.go; do \
      c=$(basename "$(dirname "$f")"); \
      CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o "/app/$c" "./cmd/$c"; \
    done; ls /app

FROM gcr.io/distroless/cc-debian13:nonroot
WORKDIR /app
COPY --from=build /app/ /app/
EXPOSE 8000
ENTRYPOINT []
CMD ["/app/backplane"]
