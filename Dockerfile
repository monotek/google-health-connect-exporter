# Base images are pinned by digest; Dependabot (docker ecosystem) bumps the
# digest along with the tag.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o google-health-exporter ./cmd

FROM gcr.io/distroless/static:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
LABEL org.opencontainers.image.source="https://github.com/monotek/google-health-connect-exporter" \
      org.opencontainers.image.description="Prometheus exporter for the Google Health API (heart rate, HRV, steps)"
COPY --from=builder --chmod=0555 /app/google-health-exporter /google-health-exporter
ENV GOOGLE_TOKEN_FILE=/data/token.json
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/google-health-exporter"]
CMD ["serve"]
