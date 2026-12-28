FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /manager ./cmd/manager

FROM alpine:3.23
RUN apk add --no-cache ca-certificates && addgroup -S manager && adduser -S -G manager manager && mkdir /data && chown manager:manager /data
COPY --from=build /manager /usr/local/bin/manager
COPY config.example.yml /etc/manager/config.yml
ENV MM_DATABASE=/data/manager.db MM_HEALTH=0.0.0.0:8080 MM_CONFIG=/etc/manager/config.yml
USER manager
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=4s --start-period=10s CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/manager"]
