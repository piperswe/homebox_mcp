# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.27 AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags="-s -w" -o /out/homebox-mcp ./cmd/homebox-mcp

# Distroless static nonroot image: no shell, no package manager, no libc,
# and no fontconfig/pango needed because charts, QR codes, and PDFs are all
# rendered in pure Go with an embedded TrueType font.
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/homebox-mcp /homebox-mcp

EXPOSE 8765

# The server defaults to stdio, but this image runs it as an always-on
# HTTP service instead — the way a client on a different host/container
# reaches it without a shared stdin/stdout pipe.
ENV MCP_TRANSPORT=http

ENTRYPOINT ["/homebox-mcp"]
