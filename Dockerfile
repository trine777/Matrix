FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /matrix-api ./cmd/matrix-api

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
COPY --from=build /matrix-api /usr/local/bin/matrix-api
EXPOSE 8000
ENTRYPOINT ["matrix-api"]
