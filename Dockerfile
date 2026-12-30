# Compilé sur la machine de build pour l'architecture cible : pas d'émulation, donc rapide.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH TARGETVARIANT
WORKDIR /src
COPY go.mod *.go *.html *.woff2 ./
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} \
    go build -trimpath -ldflags="-s -w" -o /nouvel-an .

FROM scratch
COPY --from=build /nouvel-an /nouvel-an
ENV GOMEMLIMIT=20MiB
EXPOSE 8000
VOLUME /data
ENTRYPOINT ["/nouvel-an"]
