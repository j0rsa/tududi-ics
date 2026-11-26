# Cross-compiles on the build host (no QEMU), so multi-arch builds are fast.
FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.25-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod ./
COPY *.go ./
COPY web ./web
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/tududi-ics .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/tududi-ics /tududi-ics
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/tududi-ics"]
