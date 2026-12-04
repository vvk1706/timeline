# store container (spec store, process and image): multi-stage, static binary, distroless, non-root.
FROM golang:1.23-alpine AS build
WORKDIR /src
ENV GOTOOLCHAIN=auto
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY data ./data
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/store ./cmd/store

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/store /app/store
ENV HEALTH_ADDR=:8081
USER nonroot:nonroot
ENTRYPOINT ["/app/store"]
