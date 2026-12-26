# agents container (spec agents): multi-stage, static binary, distroless, non-root.
# No database, no inbound port; the Gemini API key is a mounted secret file.
FROM golang:1.23-alpine AS build
WORKDIR /src
ENV GOTOOLCHAIN=auto
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY data ./data
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/agents ./cmd/agents

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/agents /app/agents
ENV HEALTH_ADDR=:8082
USER nonroot:nonroot
ENTRYPOINT ["/app/agents"]
