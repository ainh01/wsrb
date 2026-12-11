# wsrb — Linux Alpine, multi-stage. No .env, no volume, RAM only.
# Build:  docker build -t wsrb .
# Run:    docker run -d --rm -p 3032:3032 --name wsrb wsrb

FROM golang:1.23-alpine AS build
WORKDIR /app
COPY go.mod ./
COPY *.go ./
COPY web ./web
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o wsrb .

FROM alpine:3.20
WORKDIR /app
COPY --from=build /app/wsrb /app/wsrb
EXPOSE 3032
USER nobody
ENTRYPOINT ["/app/wsrb"]
