FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/...
RUN CGO_ENABLED=0 GOBIN=/out go install \
    -tags='no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb' \
    github.com/pressly/goose/v3/cmd/goose@v3.30.2

# One image holds every program; docker-compose picks which one to run.
FROM alpine:3.22
COPY --from=build /out/ /usr/local/bin/
COPY db/migrations /migrations
USER nobody
CMD ["/usr/local/bin/api"]