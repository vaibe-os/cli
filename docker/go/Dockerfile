FROM alpine:3.24
RUN apk add --no-cache ca-certificates git
COPY --chmod=755 vaibe /usr/local/bin/vaibe
COPY LICENSE /usr/share/licenses/vaibe/LICENSE
WORKDIR /workspace
ENTRYPOINT ["vaibe"]
