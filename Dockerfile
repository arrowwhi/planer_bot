# Общий образ: WebApp собирается в статику, бэкенд раздаёт её и API.
# Контекст сборки — корень репозитория.

FROM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY docs/openapi.yaml /src/docs/openapi.yaml
COPY web ./
RUN npm run build

FROM golang:1.27.3-alpine AS backend
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/cmd ./cmd
COPY backend/internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /planner ./cmd/planner

# В образе только бинарник, статика и корневые сертификаты; запуск от пользователя nonroot.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=backend /planner /planner
COPY --from=web /src/web/dist /web/dist
ENV PORT=8080 STATIC_DIR=/web/dist
EXPOSE 8080
ENTRYPOINT ["/planner"]
