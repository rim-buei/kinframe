FROM golang:1.27-bookworm AS build
ENV GOTOOLCHAIN=local
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG REVISION=dev
RUN CGO_ENABLED=0 go build -ldflags="-s -w -X main.revision=${REVISION}" -o /out/kinframe ./cmd/kinframe

# Runtime (alpine so Compose healthchecks can curl /healthz)
FROM alpine:3.25
ARG REVISION=dev
LABEL org.opencontainers.image.revision=$REVISION
RUN apk add --no-cache ca-certificates curl ffmpeg imagemagick imagemagick-heic libheif-libde265 \
  && adduser -D -u 65532 -g nonroot nonroot
WORKDIR /
ENV DATA_DIR=/data
COPY --from=build /out/kinframe /kinframe
COPY themes /themes
RUN mkdir -p /data && chown -R nonroot:nonroot /data /themes
USER nonroot
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["/kinframe"]
CMD ["app"]
