# Builder stage
FROM golang:1.23-alpine AS builder
WORKDIR /app

# Install dependencies
COPY go.mod go.sum ./
RUN go mod download

# Build. A small server can pass --build-arg GOMAXPROCS=1 --build-arg GOFLAGS=-p=1 to keep
# memory down; both are unset (no effect) when not given, as on Render.
ARG GOMAXPROCS
ARG GOFLAGS
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o server ./cmd/server

# Runtime stage
FROM alpine:3.19
WORKDIR /app

# Commit shown by /version when the host does not provide one (deploy/lightsail/deploy.sh sets it).
ARG APP_COMMIT=unknown
ENV APP_COMMIT=$APP_COMMIT

# Copy binary from builder
COPY --from=builder /app/server .

# Expose
EXPOSE 8080

# Run
CMD ["./server"]
