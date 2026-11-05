FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/location-service .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY --from=build /out/location-service /usr/local/bin/location-service
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/location-service"]
