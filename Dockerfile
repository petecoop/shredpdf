FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS docs
WORKDIR /docs
COPY docs/package.json docs/package-lock.json ./
RUN npm ci
COPY docs/ ./
COPY server/web/ /server/web/
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS build
ARG TARGETOS TARGETARCH VERSION=""
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY cmd ./cmd
COPY pdf ./pdf
COPY server ./server
COPY examples/embed.go examples/invoice.odt examples/invoice.json ./examples/
COPY docs/*.go ./docs/
COPY --from=docs /docs/dist ./docs/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -tags docsembed \
    -ldflags "-s -w -X main.version=${VERSION}" -o /out/shredpdf ./cmd/shredpdf

FROM debian:bookworm-slim
LABEL org.opencontainers.image.source="https://github.com/petecoop/shredpdf" \
      org.opencontainers.image.licenses="MIT"
RUN apt-get update && apt-get install -y --no-install-recommends \
    libreoffice-writer libreoffice-java-common openjdk-17-jdk-headless \
    fontconfig fonts-liberation2 fonts-crosextra-carlito tini \
    && rm -rf /var/lib/apt/lists/* \
    && useradd -m -u 10001 shredpdf && mkdir /templates
COPY --from=build /out/shredpdf /usr/local/bin/shredpdf
COPY LICENSE THIRD_PARTY_NOTICES.txt /usr/share/doc/shredpdf/
ENV HOME=/home/shredpdf LANG=C.UTF-8
USER shredpdf
WORKDIR /home/shredpdf
EXPOSE 8080
ENTRYPOINT ["/usr/bin/tini", "--", "shredpdf"]
CMD ["serve", "--addr", ":8080", "--templates", "/templates", "--docs"]
