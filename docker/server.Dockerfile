FROM golang:1.27.3-alpine3.24 AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd/ cmd/
COPY internal/ internal/
RUN CGO_ENABLED=0 go build -trimpath -o /vaibe ./cmd
FROM alpine:3.24
RUN apk add --no-cache ca-certificates git && adduser -D -u 10001 server && mkdir /data && chown server /data
COPY --from=build /vaibe /usr/local/bin/vaibe
USER server
ENTRYPOINT ["vaibe","server","--listen=:8434","--data=/data"]
