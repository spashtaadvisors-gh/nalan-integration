FROM golang:1.25-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN gofmt -w *.go \
    && go test ./... \
    && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /delivery-service .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates && addgroup -S app && adduser -S -G app app

COPY --from=builder /delivery-service /usr/local/bin/delivery-service
USER app
EXPOSE 8080 8443
ENTRYPOINT ["/usr/local/bin/delivery-service"]
