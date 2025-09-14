FROM golang:1.25-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /out/flashsale ./cmd/

FROM alpine:3.22.1
WORKDIR /app
COPY --from=builder /out/flashsale /app/flashsale
CMD ["/app/flashsale"]