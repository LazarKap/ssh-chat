FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
# Pure-Go SQLite driver, so the binary needs no libc at runtime.
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /shh-chat .

FROM alpine:3.20
RUN adduser -D -u 10001 shh && mkdir -p /data && chown shh /data
COPY --from=build /shh-chat /usr/local/bin/shh-chat
USER shh
ENV SHH_DATA=/data SHH_PORT=2222
EXPOSE 2222
VOLUME /data
ENTRYPOINT ["shh-chat"]
