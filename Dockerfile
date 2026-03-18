FROM golang:1.25-alpine AS build
ARG GIT_SHA=unknown
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags "-X main.gitSHA=${GIT_SHA}" -o /matrix-api ./cmd/matrix-api

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata python3 py3-yaml
COPY --from=build /matrix-api /usr/local/bin/matrix-api
COPY scripts/ /app/scripts/
COPY build/ /app/build/
WORKDIR /app
ENV MATRIX_W1_SCRIPT=/app/scripts/validate_room_bundle.py
EXPOSE 8000
ENTRYPOINT ["matrix-api"]
