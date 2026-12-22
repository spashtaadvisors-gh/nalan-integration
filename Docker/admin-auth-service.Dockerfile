FROM golang:1.25-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN gofmt -w *.go \
    && go test ./... \
    && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /admin-auth-service .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates && addgroup -S app && adduser -S -G app app
COPY --from=builder /admin-auth-service /usr/local/bin/admin-auth-service
USER app
EXPOSE 8446
ENTRYPOINT ["/usr/local/bin/admin-auth-service"]
