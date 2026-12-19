FROM node:24-bookworm-slim AS ui
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
COPY docs/openapi.yaml /src/docs/openapi.yaml
RUN npm run build

FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/embed.go web/
COPY --from=ui /src/web/dist web/dist
RUN CGO_ENABLED=0 go build -tags nodynamic -trimpath -ldflags="-s -w" -o /server ./cmd/server && mkdir /media-data

FROM gcr.io/distroless/static-debian12:nonroot
LABEL org.opencontainers.image.licenses="Apache-2.0"
COPY LICENSE /usr/share/licenses/stackbyline/LICENSE
COPY --from=build /server /server
COPY --from=build --chown=65532:65532 /media-data /data
ENV MEDIA_DIR=/data
USER 65532:65532
EXPOSE 3000
ENTRYPOINT ["/server"]
