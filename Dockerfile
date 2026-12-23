# syntax=docker/dockerfile:1.7

# --- build ---
# Compiles on the builder's own CPU, then targets the requested one.
FROM --platform=$BUILDPLATFORM golang:1.25-bookworm AS build
ARG TARGETOS TARGETARCH
WORKDIR /src

# Cache module downloads.
COPY go.mod go.sum* ./
RUN go mod download

COPY . .
# Until go.sum is committed, resolve it here so the build works. Commit go.sum
# to pin checksums (AGENTS.md §11.10); this step then does nothing.
RUN test -f go.sum || go mod tidy
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/memos-book-club ./cmd/memos-book-club
RUN mkdir -p /out/data

# --- runtime ---
# Distroless static nonroot, pinned by tag; for production pin by digest.
FROM gcr.io/distroless/static-debian12:nonroot
USER 65532
WORKDIR /app
COPY --from=build /out/memos-book-club /memos-book-club
# A new named volume copies this owner, so the app can write to it.
COPY --from=build --chown=65532:65532 /out/data /app/data
VOLUME ["/app/data"]
EXPOSE 8080
ENTRYPOINT ["/memos-book-club"]