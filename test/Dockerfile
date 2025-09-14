FROM golang:1.25-alpine
WORKDIR /workspace

COPY go.mod ./
RUN go mod download

COPY . ./

#CMD CGO_ENABLED=0 go test ./internal/... -v -p 1