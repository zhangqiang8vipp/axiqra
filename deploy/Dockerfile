FROM golang:1.27-alpine AS builder
WORKDIR /src
RUN apk add --no-cache git ca-certificates
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/axiqra-engine ./cmd/axiqra-engine && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/axiqra-eval ./cmd/axiqra-eval

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata && mkdir -p /data/blobs
COPY --from=builder /out/axiqra-engine /usr/local/bin/axiqra-engine
COPY --from=builder /out/axiqra-eval /usr/local/bin/axiqra-eval
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/axiqra-engine"]
CMD ["serve", "--mode=all"]
