FROM golang:1.24-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN gofmt -w *.go \
    && go test ./... \
    && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /matching-service .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates && addgroup -S app && adduser -S -G app app

COPY --from=builder /matching-service /usr/local/bin/matching-service
USER app
EXPOSE 8081 8443
ENTRYPOINT ["/usr/local/bin/matching-service"]
