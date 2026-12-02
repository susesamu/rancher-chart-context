# chartcontext + helm, e.g. as an Argo CD Config Management Plugin sidecar (docs/argocd.md).
#   docker build -t chartcontext .
FROM golang:1.26-alpine AS build
ARG VERSION=dev
WORKDIR /src
COPY . .
RUN cd cmd/chartcontext && CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w -X github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/cli.Version=${VERSION}" \
      -o /out/chartcontext .

FROM alpine:3.22 AS helm
ARG HELM_VERSION=v4.3.2
ARG TARGETARCH=amd64
RUN apk add --no-cache curl \
 && curl -fsSLO https://get.helm.sh/helm-${HELM_VERSION}-linux-${TARGETARCH}.tar.gz \
 && curl -fsSL https://get.helm.sh/helm-${HELM_VERSION}-linux-${TARGETARCH}.tar.gz.sha256sum | sha256sum -c - \
 && tar -xzf helm-${HELM_VERSION}-linux-${TARGETARCH}.tar.gz \
 && mv linux-${TARGETARCH}/helm /helm

FROM alpine:3.22
RUN apk add --no-cache ca-certificates && adduser -D -u 999 argocd
COPY --from=helm /helm /usr/local/bin/helm
COPY --from=build /out/chartcontext /usr/local/bin/chartcontext
USER 999
ENTRYPOINT ["chartcontext"]
