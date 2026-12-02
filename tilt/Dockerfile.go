FROM aquasec/trivy:0.76.2 AS trivy-source

FROM debian:bookworm-slim AS tofu-source
ARG TARGETARCH
ARG TOFU_VERSION=1.13.10
ARG TOFU_SHA256_AMD64=c1f0d6b34d8328f963d3b1ad10896fae30a6c6890596190ffef477dab991090f
ARG TOFU_SHA256_ARM64=e8febf96590c59f40bda6a3ea152847eebea8ec5efe7a39ba1d53a979e230cb3
RUN apt-get update \
  && apt-get install -y --no-install-recommends ca-certificates curl unzip \
  && rm -rf /var/lib/apt/lists/*
RUN set -eux; \
  arch="${TARGETARCH:-amd64}"; \
  case "$arch" in \
    amd64) sha="$TOFU_SHA256_AMD64" ;; \
    arm64) sha="$TOFU_SHA256_ARM64" ;; \
    *) echo "unsupported architecture: $arch" >&2; exit 1 ;; \
  esac; \
  curl -fsSL -o /tmp/tofu.zip \
    "https://github.com/opentofu/opentofu/releases/download/v${TOFU_VERSION}/tofu_${TOFU_VERSION}_linux_${arch}.zip"; \
  echo "${sha}  /tmp/tofu.zip" | sha256sum -c -; \
  unzip -o /tmp/tofu.zip tofu -d /usr/local/bin; \
  chmod 0755 /usr/local/bin/tofu

FROM golang:1.26.10 AS server-runtime
WORKDIR /workspace
COPY api/v1alpha1/go.mod api/v1alpha1/go.sum api/v1alpha1/
COPY pkg/agentassembly/go.mod pkg/agentassembly/
COPY pkg/hclschema/go.mod pkg/hclschema/go.sum pkg/hclschema/
COPY pkg/jev/go.mod pkg/jev/
COPY pkg/mcp/go.mod pkg/mcp/go.sum pkg/mcp/
COPY pkg/oci/go.mod pkg/oci/go.sum pkg/oci/
COPY pkg/schematic/go.mod pkg/schematic/go.sum pkg/schematic/
COPY pkg/storage/go.mod pkg/storage/go.sum pkg/storage/
COPY pkg/utils/go.mod pkg/utils/go.sum pkg/utils/
COPY pkg/signing/go.mod pkg/signing/go.sum pkg/signing/
COPY services/server/go.mod services/server/go.sum services/server/
RUN go work init ./api/v1alpha1 ./pkg/agentassembly ./pkg/hclschema ./pkg/jev ./pkg/mcp ./pkg/oci ./pkg/schematic ./pkg/storage ./pkg/utils ./pkg/signing ./services/server \
  && cd services/server && go mod download
COPY api/v1alpha1/ api/v1alpha1/
COPY pkg/agentassembly/ pkg/agentassembly/
COPY pkg/hclschema/ pkg/hclschema/
COPY pkg/jev/ pkg/jev/
COPY pkg/mcp/ pkg/mcp/
COPY pkg/oci/ pkg/oci/
COPY pkg/schematic/ pkg/schematic/
COPY pkg/storage/ pkg/storage/
COPY pkg/utils/ pkg/utils/
COPY pkg/signing/ pkg/signing/
COPY services/server/ services/server/
RUN cd services/server && CGO_ENABLED=0 go build -o /workspace/bin/server . \
  && chown -R 65532:65532 /workspace
COPY --from=tofu-source /usr/local/bin/tofu /usr/local/bin/tofu
ENV GOCACHE=/workspace/.cache/go-build
USER 65532:65532

FROM golang:1.26.10 AS depot-runtime
WORKDIR /workspace
COPY api/v1alpha1/go.mod api/v1alpha1/go.sum api/v1alpha1/
COPY pkg/agentassembly/go.mod pkg/agentassembly/
COPY pkg/agentspec/go.mod pkg/agentspec/go.sum pkg/agentspec/
COPY pkg/archive/go.mod pkg/archive/
COPY pkg/github/go.mod pkg/github/go.sum pkg/github/
COPY pkg/hclschema/go.mod pkg/hclschema/go.sum pkg/hclschema/
COPY pkg/jev/go.mod pkg/jev/
COPY pkg/mcp/go.mod pkg/mcp/go.sum pkg/mcp/
COPY pkg/oci/go.mod pkg/oci/go.sum pkg/oci/
COPY pkg/ocibuild/go.mod pkg/ocibuild/go.sum pkg/ocibuild/
COPY pkg/registry/go.mod pkg/registry/
COPY pkg/schematic/go.mod pkg/schematic/go.sum pkg/schematic/
COPY pkg/signing/go.mod pkg/signing/go.sum pkg/signing/
COPY pkg/storage/go.mod pkg/storage/go.sum pkg/storage/
COPY pkg/utils/go.mod pkg/utils/
COPY services/depot/go.mod services/depot/go.sum services/depot/
COPY services/server/go.mod services/server/go.sum services/server/
COPY services/version/go.mod services/version/go.sum services/version/
RUN go work init ./api/v1alpha1 ./pkg/agentassembly ./pkg/agentspec ./pkg/archive ./pkg/github ./pkg/hclschema ./pkg/jev ./pkg/mcp ./pkg/oci ./pkg/ocibuild ./pkg/registry ./pkg/schematic ./pkg/signing ./pkg/storage ./pkg/utils ./services/depot ./services/server ./services/version \
  && cd services/depot && go mod download
COPY api/v1alpha1/ api/v1alpha1/
COPY pkg/agentassembly/ pkg/agentassembly/
COPY pkg/github/ pkg/github/
COPY pkg/hclschema/ pkg/hclschema/
COPY pkg/mcp/ pkg/mcp/
COPY pkg/oci/ pkg/oci/
COPY pkg/registry/ pkg/registry/
COPY pkg/schematic/ pkg/schematic/
COPY pkg/storage/ pkg/storage/
COPY services/depot/ services/depot/
RUN cd services/depot && CGO_ENABLED=0 go build -o /workspace/bin/depot-controller ./cmd \
  && chown -R 65532:65532 /workspace
ENV GOCACHE=/workspace/.cache/go-build
USER 65532:65532

FROM golang:1.26.10 AS iac-runtime
WORKDIR /workspace
COPY api/v1alpha1/go.mod api/v1alpha1/go.sum api/v1alpha1/
COPY pkg/utils/go.mod pkg/utils/go.sum pkg/utils/
COPY services/iac/go.mod services/iac/go.sum services/iac/
RUN go work init ./api/v1alpha1 ./pkg/utils ./services/iac \
  && cd services/iac && go mod download
COPY api/v1alpha1/ api/v1alpha1/
COPY pkg/utils/ pkg/utils/
COPY services/iac/ services/iac/
RUN cd services/iac && CGO_ENABLED=0 go build -o /workspace/bin/iac-controller ./cmd \
  && chown -R 65532:65532 /workspace
ENV GOCACHE=/workspace/.cache/go-build
USER 65532:65532

FROM golang:1.26.10 AS agent-runtime
WORKDIR /workspace
COPY api/v1alpha1/go.mod api/v1alpha1/go.sum api/v1alpha1/
COPY pkg/utils/go.mod pkg/utils/go.sum pkg/utils/
COPY services/agent/go.mod services/agent/go.sum services/agent/
RUN go work init ./api/v1alpha1 ./pkg/utils ./services/agent \
  && cd services/agent && go mod download
COPY api/v1alpha1/ api/v1alpha1/
COPY pkg/utils/ pkg/utils/
COPY services/agent/ services/agent/
RUN cd services/agent && CGO_ENABLED=0 go build -o /workspace/bin/agent-controller ./cmd \
  && chown -R 65532:65532 /workspace
ENV GOCACHE=/workspace/.cache/go-build
USER 65532:65532

FROM golang:1.26.10 AS oci-runtime
WORKDIR /workspace
COPY api/v1alpha1/go.mod api/v1alpha1/go.sum api/v1alpha1/
COPY services/oci/go.mod services/oci/go.sum services/oci/
RUN go work init ./api/v1alpha1 ./services/oci \
  && cd services/oci && go mod download
COPY api/v1alpha1/ api/v1alpha1/
COPY services/oci/ services/oci/
RUN cd services/oci && CGO_ENABLED=0 go build -o /workspace/bin/oci-controller ./cmd \
  && chown -R 65532:65532 /workspace
ENV GOCACHE=/workspace/.cache/go-build
USER 65532:65532

FROM golang:1.26.10 AS version-runtime
WORKDIR /workspace
COPY api/v1alpha1/go.mod api/v1alpha1/go.sum api/v1alpha1/
COPY pkg/github/go.mod pkg/github/go.sum pkg/github/
COPY pkg/registry/go.mod pkg/registry/
COPY pkg/storage/go.mod pkg/storage/go.sum pkg/storage/
COPY pkg/hclschema/go.mod pkg/hclschema/go.sum pkg/hclschema/
COPY pkg/utils/go.mod pkg/utils/go.sum pkg/utils/
COPY pkg/agentspec/go.mod pkg/agentspec/go.sum pkg/agentspec/
COPY pkg/archive/go.mod pkg/archive/
COPY pkg/jev/go.mod pkg/jev/
COPY pkg/mcp/go.mod pkg/mcp/go.sum pkg/mcp/
COPY pkg/oci/go.mod pkg/oci/go.sum pkg/oci/
COPY pkg/ocibuild/go.mod pkg/ocibuild/go.sum pkg/ocibuild/
COPY pkg/signing/go.mod pkg/signing/go.sum pkg/signing/
COPY services/version/go.mod services/version/go.sum services/version/
RUN go work init ./api/v1alpha1 ./pkg/github ./pkg/registry ./pkg/storage ./pkg/hclschema ./pkg/utils ./pkg/agentspec ./pkg/archive ./pkg/jev ./pkg/mcp ./pkg/oci ./pkg/ocibuild ./pkg/signing ./services/version \
  && cd services/version && go mod download
COPY api/v1alpha1/ api/v1alpha1/
COPY pkg/github/ pkg/github/
COPY pkg/registry/ pkg/registry/
COPY pkg/storage/ pkg/storage/
COPY pkg/hclschema/ pkg/hclschema/
COPY pkg/utils/ pkg/utils/
COPY pkg/agentspec/ pkg/agentspec/
COPY pkg/archive/ pkg/archive/
COPY pkg/jev/ pkg/jev/
COPY pkg/mcp/ pkg/mcp/
COPY pkg/oci/ pkg/oci/
COPY pkg/ocibuild/ pkg/ocibuild/
COPY pkg/signing/ pkg/signing/
COPY services/version/ services/version/
RUN cd services/version && CGO_ENABLED=0 go build -o /workspace/bin/version-controller ./cmd \
  && chown -R 65532:65532 /workspace
COPY --from=tofu-source /usr/local/bin/tofu /usr/local/bin/tofu
ENV GOCACHE=/workspace/.cache/go-build
USER 65532:65532

FROM version-runtime AS version-dev
USER 0
COPY --from=trivy-source /usr/local/bin/trivy /usr/local/bin/trivy
USER 65532:65532