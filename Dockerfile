FROM golang:1.25-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY *.go ./
COPY cmd ./cmd
COPY pdf ./pdf
COPY server ./server
COPY examples/embed.go examples/invoice.odt examples/invoice.json ./examples/
RUN CGO_ENABLED=0 go build -trimpath -o /out/shredpdf ./cmd/shredpdf

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
    libreoffice-writer libreoffice-java-common openjdk-17-jdk-headless \
    fontconfig fonts-liberation2 fonts-crosextra-carlito tini \
    && rm -rf /var/lib/apt/lists/* \
    && useradd -m -u 10001 shredpdf && mkdir /templates
COPY --from=build /out/shredpdf /usr/local/bin/shredpdf
ENV HOME=/home/shredpdf LANG=C.UTF-8
USER shredpdf
WORKDIR /home/shredpdf
EXPOSE 8080
ENTRYPOINT ["/usr/bin/tini", "--", "shredpdf"]
CMD ["serve", "--addr", ":8080", "--templates", "/templates"]
