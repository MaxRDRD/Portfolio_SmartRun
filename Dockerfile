FROM golang:1.26.1-bookworm AS builder

WORKDIR /src

# Кэшируем слой зависимостей отдельно от исходного кода
COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG TARGETOS=linux
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/smartrun ./cmd/app && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/smartrun-analytics ./cmd/analytics

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -S appgroup && adduser -S appuser -G appgroup

WORKDIR /app

COPY --from=builder /out/smartrun /app/smartrun
COPY --from=builder /out/smartrun-analytics /app/smartrun-analytics
COPY ui ./ui
COPY migrations ./migrations

RUN chown -R appuser:appgroup /app

USER appuser

EXPOSE 8080 50051

ENTRYPOINT ["/app/smartrun"]
