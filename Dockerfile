FROM golang:1.27 AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -o /out/server ./cmd/server && \
    CGO_ENABLED=0 GOOS=linux go build -o /out/seed ./cmd/seed && \
    CGO_ENABLED=0 GOOS=linux go build -o /out/bench ./cmd/bench

FROM debian:bookworm-slim

WORKDIR /app

COPY --from=builder /out/server /app/server
COPY --from=builder /out/seed /app/seed
COPY --from=builder /out/bench /app/bench
COPY sql/schema.sql /app/sql/schema.sql

EXPOSE 8080

ENTRYPOINT ["/app/server"]
