# syntax=docker/dockerfile:1.7

# --- build ---
FROM golang:1.25-bookworm AS build
WORKDIR /src

# Cache module downloads.
COPY go.mod go.sum* ./
RUN go mod download

COPY . .
# Until go.sum is committed, resolve it here so the build works. Commit go.sum
# to pin checksums (AGENTS.md §11.10); this step then does nothing.
RUN test -f go.sum || go mod tidy
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/booktracker ./cmd/booktracker

# --- runtime ---
# Distroless static nonroot, pinned by tag; for production pin by digest.
FROM gcr.io/distroless/static-debian12:nonroot
USER 65532
WORKDIR /app
COPY --from=build /out/booktracker /booktracker
VOLUME ["/app/data"]
EXPOSE 8080
ENTRYPOINT ["/booktracker"]