FROM golang:1.24-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN gofmt -w *.go \
    && go test ./... \
    && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /websocket-gateway .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates && addgroup -S app && adduser -S -G app app

COPY certs/websocket-gateway.crt /etc/routerunner/tls/websocket-gateway.crt
COPY certs/websocket-gateway.key /etc/routerunner/tls/websocket-gateway.key
COPY certs/notification-service-ca.crt /usr/local/share/ca-certificates/notification-service-ca.crt
COPY certs/matching-service-ca.crt /usr/local/share/ca-certificates/matching-service-ca.crt
COPY certs/delivery-service-ca.crt /usr/local/share/ca-certificates/delivery-service-ca.crt
RUN chown app:app /etc/routerunner/tls/websocket-gateway.key \
    && chmod 400 /etc/routerunner/tls/websocket-gateway.key \
    && chmod 644 /etc/routerunner/tls/websocket-gateway.crt \
    && chmod 644 /usr/local/share/ca-certificates/notification-service-ca.crt \
    && chmod 644 /usr/local/share/ca-certificates/matching-service-ca.crt \
    && chmod 644 /usr/local/share/ca-certificates/delivery-service-ca.crt \
    && update-ca-certificates

COPY --from=builder /websocket-gateway /usr/local/bin/websocket-gateway
USER app
EXPOSE 8443
ENTRYPOINT ["/usr/local/bin/websocket-gateway"]
