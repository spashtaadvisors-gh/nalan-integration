FROM golang:1.24-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go test ./... \
    && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /mobile-auth-service .

FROM alpine:3.21
RUN addgroup -S app && adduser -S -G app app
COPY --from=builder /mobile-auth-service /usr/local/bin/mobile-auth-service
USER app
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/mobile-auth-service"]
