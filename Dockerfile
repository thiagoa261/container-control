FROM golang:1.27.5-alpine AS build
WORKDIR /src

# A CLI do Tailwind depende destas bibliotecas.
RUN apk add --no-cache libstdc++ libgcc

COPY go.mod go.sum ./
RUN go mod download

COPY scripts/tools.sh scripts/
RUN sh scripts/tools.sh

COPY . .
RUN sh scripts/build.sh
RUN CGO_ENABLED=0 go test ./...
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /container-control ./cmd/container-control

FROM gcr.io/distroless/static-debian12
COPY --from=build /container-control /container-control

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD ["/container-control", "healthcheck"]

ENTRYPOINT ["/container-control"]
