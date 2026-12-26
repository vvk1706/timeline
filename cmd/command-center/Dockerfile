# syntax=docker/dockerfile:1
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/command-center ./cmd/command-center

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /
COPY --from=build /out/command-center /command-center
USER nonroot:nonroot
EXPOSE 8080
ENV HTTP_ADDR=":8080"
HEALTHCHECK --interval=5s --timeout=2s --retries=3 CMD ["/command-center", "-healthcheck"]
ENTRYPOINT ["/command-center"]
