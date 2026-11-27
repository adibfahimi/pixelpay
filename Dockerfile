FROM golang:1.27-alpine AS builder

WORKDIR /build

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ENV CGO_ENABLED=0 GOOS=linux GOARCH=amd64
RUN go build -trimpath -ldflags="-s -w" -o main ./node/main.go

FROM scratch

COPY --from=builder ["/build/main", "/"]

EXPOSE 3000
USER 65532:65532

ENTRYPOINT ["/main"]
