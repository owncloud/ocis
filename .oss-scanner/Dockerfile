# Build environment for Anthropic OSS Scanner (https://github.com/anthropics/oss-scanner).
#
# The scanner builds this image with network access, using a checkout of this repository as the build
# context, and then audits it with the network disabled. Everything needed to build oCIS, run its Go unit
# tests and build the web UI must therefore be fetched here.
FROM docker.io/library/golang:1.27.3-trixie

ENV DEBIAN_FRONTEND=noninteractive \
    COREPACK_ENABLE_DOWNLOAD_PROMPT=0 \
    GOTOOLCHAIN=local \
    GOFLAGS=-mod=vendor

# libvips for the thumbnails service (built with the enable_vips tag like the release images).
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates curl git make jq procps pkg-config libvips-dev \
    && rm -rf /var/lib/apt/lists/*

# Node.js for the web UI (web/package.json requires Node >= 24.15).
COPY --from=docker.io/library/node:24-trixie /usr/local/bin/node /usr/local/bin/node
COPY --from=docker.io/library/node:24-trixie /usr/local/lib/node_modules /usr/local/lib/node_modules
RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
    && ln -s ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx \
    && ln -s ../lib/node_modules/corepack/dist/corepack.js /usr/local/bin/corepack \
    && node --version

COPY . /src
WORKDIR /src

# Web UI: install dependencies (kept for offline unit tests) and build the assets that services/web embeds.
# The pnpm version comes from web/package.json. The vite build needs more than Node's default heap.
RUN cd web \
    && export NODE_OPTIONS=--max-old-space-size=6144 \
    && corepack enable \
    && pnpm install --frozen-lockfile \
    && pnpm build \
    && cp config/config.json.dist dist/ \
    && cp -r dist/. ../services/web/assets/core/

# Go dependencies are vendored; generated code (mocks, KQL parser, protobuf) is committed.
RUN make -C ocis build TAGS=enable_vips \
    && ln -s /src/ocis/bin/ocis /usr/local/bin/ocis \
    && ocis version --skip-services

# Compile every package and every test binary once, so later builds, tests and reproducers are fast offline.
RUN go build -tags enable_vips ./... \
    && go test -tags enable_vips -count=1 -run '^$' ./... > /dev/null

# Baseline tests for security-sensitive areas. A failing test must not abort the build.
RUN go test -tags enable_vips -short -p 4 -timeout 20m \
      ./services/proxy/... ./services/graph/... ./services/auth-app/... ./services/ocs/... \
      ./services/webdav/... ./services/settings/... ./ocis-pkg/... \
    || echo 'WARNING: baseline Go tests reported failures'

# Reproducers and patches must build with the network disabled.
ENV GOPROXY=off \
    GOSUMDB=off

CMD ["bash"]
