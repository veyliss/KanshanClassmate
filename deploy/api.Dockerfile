FROM golang:1.25-alpine AS build
WORKDIR /src
ARG GOPROXY=https://proxy.golang.org,direct
COPY server/api/go.mod server/api/go.sum ./
RUN go mod download
COPY server/api/ .
RUN CGO_ENABLED=0 go build -trimpath -o /out/api ./cmd/api
RUN CGO_ENABLED=0 go build -trimpath -o /out/zhihu-tools ./cmd/zhihu-tools

FROM alpine:3.22
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
RUN adduser -D -u 10001 kanshan && mkdir /data && chown kanshan /data
USER kanshan
WORKDIR /data
COPY --from=build /out/api /usr/local/bin/kanshan-api
COPY --from=build /out/zhihu-tools /usr/local/bin/zhihu-tools
ENTRYPOINT ["/usr/local/bin/kanshan-api"]
