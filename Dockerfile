# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod main.go ./
COPY web/ web/
RUN gofmt -w main.go && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /wxproxy .

FROM alpine:3.23
RUN apk add --no-cache ca-certificates
LABEL org.opencontainers.image.title="wxproxy" org.opencontainers.image.version="1.0.1" \
      org.opencontainers.image.licenses="PolyForm-Noncommercial-1.0.0"
COPY --from=build /wxproxy /usr/local/bin/wxproxy
COPY LICENSE NOTICE-UPSTREAM.txt /usr/share/licenses/wxproxy/
USER 10101:10101
EXPOSE 18880 18881
ENTRYPOINT ["/usr/local/bin/wxproxy"]
