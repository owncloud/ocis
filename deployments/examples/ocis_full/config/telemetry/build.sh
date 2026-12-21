#!/bin/sh
# Builds the linux binaries into ./bin: ocis with the telemetry service (mounted over /usr/bin/ocis) and the
# receiver and seed. ocis needs cgo, hence the golang container (GOLANG_IMAGE). The ocis ldflags are the
# path settings of the docker release build (.make/release.mk).
set -e
HERE="$(cd "$(dirname "$0")" && pwd)"
REPO="$(cd "$HERE/../../../../.." && pwd)"
mkdir -p "$HERE/bin"
docker run --rm \
  -v "$REPO":/src:ro -v "$HERE/bin":/out -v ocis-telemetry-gocache:/cache -v ocis-telemetry-gomod:/go/pkg/mod \
  -w /src -e GOCACHE=/cache -e GOWORK=off -e GOTOOLCHAIN=auto \
  "${GOLANG_IMAGE:-golang:1.26}" sh -c '
    D=github.com/owncloud/ocis/v2/ocis-pkg/config/defaults
    for t in receiver seed; do
      (cd deployments/examples/ocis_full/config/telemetry && CGO_ENABLED=0 go build -mod=mod -o /out/telemetry-$t ./$t)
    done
    CGO_ENABLED=1 go build -mod=vendor -tags netgo \
      -ldflags "-extldflags -static -X $D.BaseDataPathType=path -X $D.BaseDataPathValue=/var/lib/ocis -X $D.BaseConfigPathType=path -X $D.BaseConfigPathValue=/etc/ocis" \
      -o /out/ocis ./ocis/cmd/ocis'
