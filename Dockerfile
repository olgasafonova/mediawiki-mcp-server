# Build stage. It runs on the build machine's own platform and cross-compiles:
# compiling Go for arm64 in an emulator took over 7 minutes on an amd64 runner.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder

WORKDIR /app

# Install git for version info
RUN apk add --no-cache git

# Copy go mod files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build binary. POSTHOG_PROJECT_TOKEN is the PostHog project key for opt-in
# usage analytics (see README, "Usage analytics"). It is public by design: it can
# only send events, and does nothing until MEDIAWIKI_ANALYTICS=1 is set. A build
# argument, not a build secret, because a changed secret would not rebuild a
# cached layer.
ARG VERSION=dev
ARG POSTHOG_PROJECT_TOKEN=
# Set by BuildKit to the platform the image is for
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -ldflags="-w -s -X main.ServerVersion=${VERSION} -X main.posthogToken=${POSTHOG_PROJECT_TOKEN}" -o mediawiki-mcp-server .

# Runtime stage
FROM alpine:3.24

# MCP Registry label for OCI validation
LABEL io.modelcontextprotocol.server.name="io.github.olgasafonova/mediawiki-mcp-server"

# Install ca-certificates for HTTPS and poppler-utils for PDF support
ARG CERT_REFRESH=unset
RUN echo "ca-certificates refresh: ${CERT_REFRESH}" && apk add --no-cache ca-certificates poppler-utils

WORKDIR /app

# Copy binary from builder
COPY --from=builder /app/mediawiki-mcp-server .

# Create non-root user
RUN adduser -D -u 1000 mcp
USER mcp

# Default to HTTP mode on port 8080
EXPOSE 8080

# Health check
HEALTHCHECK --interval=30s --timeout=10s --start-period=5s --retries=3 \
    CMD wget --no-verbose --tries=1 --spider http://localhost:8080/health || exit 1

ENTRYPOINT ["./mediawiki-mcp-server"]
CMD ["-http", ":8080"]
