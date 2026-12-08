# syntax=docker/dockerfile:1
FROM node:24-alpine AS web-build
WORKDIR /src/web
COPY web/package.json web/pnpm-workspace.yaml web/pnpm-lock.yaml ./
COPY web/site/package.json ./site/package.json
COPY web/admin/package.json ./admin/package.json
RUN npm install --global "$(node -p 'require("./package.json").packageManager.split("+")[0]')" \
    && pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

FROM golang:1.26-alpine AS go-build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY migrations/ ./migrations/
RUN CGO_ENABLED=0 go build -trimpath -o /out/api ./cmd/api \
    && CGO_ENABLED=0 go build -trimpath -o /out/migrate ./cmd/migrate \
    && CGO_ENABLED=0 go build -trimpath -o /out/admin-account ./cmd/admin-account

FROM alpine:3.23
WORKDIR /app
RUN apk add --no-cache ca-certificates \
    && addgroup -S -g 10001 torotoro \
    && adduser -S -D -H -u 10001 -G torotoro torotoro \
    && mkdir /app/media \
    && chown 10001:10001 /app/media
COPY --from=go-build /out/api /out/migrate /out/admin-account ./
COPY --from=web-build /src/web/site/dist ./web/site
COPY --from=web-build /src/web/admin/dist ./web/admin
ENV HTTP_ADDR=:8080 SITE_DIR=/app/web/site ADMIN_DIR=/app/web/admin MEDIA_DIR=/app/media
EXPOSE 8080
USER 10001:10001
CMD ["/app/api"]
