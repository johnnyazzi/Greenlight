# Builds the React UI and the Go server into one small image.
FROM node:22-alpine AS web
WORKDIR /web
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

FROM golang:1.26-alpine AS api
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /greenlight ./cmd/greenlight

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 greenlight && mkdir -p /data && chown greenlight /data
COPY --from=api /greenlight /usr/local/bin/greenlight
COPY --from=web /web/dist /srv/web
USER greenlight
ENV GREENLIGHT_ADDR=:8080 \
    GREENLIGHT_STATIC_DIR=/srv/web \
    GREENLIGHT_DATA_DIR=/data
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["greenlight"]
