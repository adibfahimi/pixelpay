FROM golang:1.27-alpine AS builder

WORKDIR /build

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ENV CGO_ENABLED=0 GOOS=linux GOARCH=amd64
RUN go build -trimpath -ldflags="-s -w" -o main ./cmd/node

FROM alpine:3.22

RUN addgroup -g 65532 -S app \
    && adduser -u 65532 -S -G app app \
    && mkdir -p /data \
    && chown app:app /data

COPY --from=builder --chown=app:app /build/main /usr/local/bin/pixelpay-node

WORKDIR /data
VOLUME ["/data"]

EXPOSE 3000
USER 65532:65532

ENTRYPOINT ["pixelpay-node"]
CMD ["-listen", "127.0.0.1:3000"]
