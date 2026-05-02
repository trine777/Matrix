FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /matrix-api ./cmd/matrix-api

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata python3 py3-yaml postgresql17-client poppler-utils
COPY --from=build /matrix-api /usr/local/bin/matrix-api
COPY scripts/ /app/scripts/
COPY build/ /app/build/
COPY web/ /app/web/
COPY db/migrations/ /app/db/migrations/
RUN chmod +x /app/scripts/migrate.sh
WORKDIR /app
ENV MATRIX_W1_SCRIPT=/app/scripts/validate_room_bundle.py
EXPOSE 8000
CMD ["matrix-api"]
