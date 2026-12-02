version_settings(constraint='>=0.33.20')
allow_k8s_contexts('kind-opendepot')
update_settings(max_parallel_updates=6)

load('ext://restart_process', 'docker_build_with_restart')

go_image_ignores = [
    '**/*_test.go',
    '**/bin',
    '**/bin/**',
    '**/config',
    '**/config/**',
    '**/hack',
    '**/hack/**',
    '**/test',
    '**/test/**',
    '**/cover.out',
    '**/Dockerfile',
    '**/Makefile',
    '**/PROJECT',
    '**/README.md',
    '**/sample.yaml',
]

docker_build_with_restart(
    'ghcr.io/tonedefdev/opendepot/server',
    '.',
    dockerfile='tilt/Dockerfile.go',
    target='server-runtime',
    only=['tilt/Dockerfile.go', 'services/server', 'api/v1alpha1', 'pkg/agentassembly', 'pkg/hclschema', 'pkg/jev', 'pkg/mcp', 'pkg/oci', 'pkg/schematic', 'pkg/storage', 'pkg/utils', 'pkg/signing'],
    ignore=go_image_ignores,
    entrypoint=['/workspace/bin/server'],
    live_update=[
        fall_back_on([
            'api/v1alpha1/go.mod',
            'api/v1alpha1/go.sum',
            'pkg/agentassembly/go.mod',
            'pkg/hclschema/go.mod',
            'pkg/hclschema/go.sum',
            'pkg/jev/go.mod',
            'pkg/mcp/go.mod',
            'pkg/mcp/go.sum',
            'pkg/oci/go.mod',
            'pkg/oci/go.sum',
            'pkg/schematic/go.mod',
            'pkg/schematic/go.sum',
            'pkg/storage/go.mod',
            'pkg/storage/go.sum',
            'pkg/utils/go.mod',
            'pkg/utils/go.sum',
            'pkg/signing/go.mod',
            'pkg/signing/go.sum',
            'services/server/go.mod',
            'services/server/go.sum',
            'tilt/Dockerfile.go',
        ]),
        sync('services/server', '/workspace/services/server'),
        sync('api/v1alpha1', '/workspace/api/v1alpha1'),
        sync('pkg/agentassembly', '/workspace/pkg/agentassembly'),
        sync('pkg/hclschema', '/workspace/pkg/hclschema'),
        sync('pkg/jev', '/workspace/pkg/jev'),
        sync('pkg/mcp', '/workspace/pkg/mcp'),
        sync('pkg/oci', '/workspace/pkg/oci'),
        sync('pkg/schematic', '/workspace/pkg/schematic'),
        sync('pkg/storage', '/workspace/pkg/storage'),
        sync('pkg/utils', '/workspace/pkg/utils'),
        sync('pkg/signing', '/workspace/pkg/signing'),
        run('cd /workspace/services/server && CGO_ENABLED=0 go build -o /workspace/bin/server .', trigger=[
            'services/server',
            'api/v1alpha1',
            'pkg/agentassembly',
            'pkg/hclschema',
            'pkg/jev',
            'pkg/mcp',
            'pkg/oci',
            'pkg/schematic',
            'pkg/storage',
            'pkg/utils',
            'pkg/signing',
        ]),
    ],
)

docker_build_with_restart(
    'ghcr.io/tonedefdev/opendepot/depot-controller',
    '.',
    dockerfile='tilt/Dockerfile.go',
    target='depot-runtime',
    only=['tilt/Dockerfile.go', 'services/depot', 'services/server', 'services/version', 'api/v1alpha1', 'pkg/agentassembly', 'pkg/agentspec', 'pkg/archive', 'pkg/github', 'pkg/hclschema', 'pkg/jev', 'pkg/mcp', 'pkg/oci', 'pkg/ocibuild', 'pkg/registry', 'pkg/schematic', 'pkg/signing', 'pkg/storage', 'pkg/utils'],
    ignore=go_image_ignores,
    entrypoint=['/workspace/bin/depot-controller'],
    live_update=[
        fall_back_on([
            'api/v1alpha1/go.mod',
            'api/v1alpha1/go.sum',
            'pkg/agentassembly/go.mod',
            'pkg/agentspec/go.mod',
            'pkg/agentspec/go.sum',
            'pkg/archive/go.mod',
            'pkg/github/go.mod',
            'pkg/github/go.sum',
            'pkg/hclschema/go.mod',
            'pkg/hclschema/go.sum',
            'pkg/jev/go.mod',
            'pkg/mcp/go.mod',
            'pkg/mcp/go.sum',
            'pkg/oci/go.mod',
            'pkg/oci/go.sum',
            'pkg/ocibuild/go.mod',
            'pkg/ocibuild/go.sum',
            'pkg/registry/go.mod',
            'pkg/schematic/go.mod',
            'pkg/schematic/go.sum',
            'pkg/signing/go.mod',
            'pkg/signing/go.sum',
            'pkg/storage/go.mod',
            'pkg/storage/go.sum',
            'pkg/utils/go.mod',
            'pkg/utils/go.sum',
            'services/depot/go.mod',
            'services/depot/go.sum',
            'services/server/go.mod',
            'services/server/go.sum',
            'services/version/go.mod',
            'services/version/go.sum',
            'tilt/Dockerfile.go',
        ]),
        sync('services/depot', '/workspace/services/depot'),
        sync('api/v1alpha1', '/workspace/api/v1alpha1'),
        sync('pkg/agentassembly', '/workspace/pkg/agentassembly'),
        sync('pkg/github', '/workspace/pkg/github'),
        sync('pkg/hclschema', '/workspace/pkg/hclschema'),
        sync('pkg/mcp', '/workspace/pkg/mcp'),
        sync('pkg/oci', '/workspace/pkg/oci'),
        sync('pkg/registry', '/workspace/pkg/registry'),
        sync('pkg/schematic', '/workspace/pkg/schematic'),
        sync('pkg/storage', '/workspace/pkg/storage'),
        run('cd /workspace/services/depot && CGO_ENABLED=0 go build -o /workspace/bin/depot-controller ./cmd', trigger=[
            'services/depot',
            'api/v1alpha1',
            'pkg/agentassembly',
            'pkg/github',
            'pkg/hclschema',
            'pkg/mcp',
            'pkg/oci',
            'pkg/registry',
            'pkg/schematic',
            'pkg/storage',
        ]),
    ],
)

docker_build_with_restart(
    'ghcr.io/tonedefdev/opendepot/iac-controller',
    '.',
    dockerfile='tilt/Dockerfile.go',
    target='iac-runtime',
    only=['tilt/Dockerfile.go', 'services/iac', 'api/v1alpha1', 'pkg/utils'],
    ignore=go_image_ignores,
    entrypoint=['/workspace/bin/iac-controller'],
    live_update=[
        fall_back_on([
            'api/v1alpha1/go.mod',
            'api/v1alpha1/go.sum',
            'pkg/utils/go.mod',
            'pkg/utils/go.sum',
            'services/iac/go.mod',
            'services/iac/go.sum',
            'tilt/Dockerfile.go',
        ]),
        sync('services/iac', '/workspace/services/iac'),
        sync('api/v1alpha1', '/workspace/api/v1alpha1'),
        sync('pkg/utils', '/workspace/pkg/utils'),
        run('cd /workspace/services/iac && CGO_ENABLED=0 go build -o /workspace/bin/iac-controller ./cmd', trigger=[
            'services/iac',
            'api/v1alpha1',
            'pkg/utils',
        ]),
    ],
)

docker_build_with_restart(
    'ghcr.io/tonedefdev/opendepot/oci-controller',
    '.',
    dockerfile='tilt/Dockerfile.go',
    target='oci-runtime',
    only=['tilt/Dockerfile.go', 'services/oci', 'api/v1alpha1'],
    ignore=go_image_ignores,
    entrypoint=['/workspace/bin/oci-controller'],
    live_update=[
        fall_back_on([
            'api/v1alpha1/go.mod',
            'api/v1alpha1/go.sum',
            'services/oci/go.mod',
            'services/oci/go.sum',
            'tilt/Dockerfile.go',
        ]),
        sync('services/oci', '/workspace/services/oci'),
        sync('api/v1alpha1', '/workspace/api/v1alpha1'),
        run('cd /workspace/services/oci && CGO_ENABLED=0 go build -o /workspace/bin/oci-controller ./cmd', trigger=[
            'services/oci',
            'api/v1alpha1',
        ]),
    ],
)

docker_build_with_restart(
    'ghcr.io/tonedefdev/opendepot/agent-controller',
    '.',
    dockerfile='tilt/Dockerfile.go',
    target='agent-runtime',
    only=['tilt/Dockerfile.go', 'services/agent', 'api/v1alpha1', 'pkg/utils'],
    ignore=go_image_ignores,
    entrypoint=['/workspace/bin/agent-controller'],
    live_update=[
        fall_back_on([
            'api/v1alpha1/go.mod',
            'api/v1alpha1/go.sum',
            'pkg/utils/go.mod',
            'pkg/utils/go.sum',
            'services/agent/go.mod',
            'services/agent/go.sum',
            'tilt/Dockerfile.go',
        ]),
        sync('services/agent', '/workspace/services/agent'),
        sync('api/v1alpha1', '/workspace/api/v1alpha1'),
        sync('pkg/utils', '/workspace/pkg/utils'),
        run('cd /workspace/services/agent && CGO_ENABLED=0 go build -o /workspace/bin/agent-controller ./cmd', trigger=[
            'services/agent',
            'api/v1alpha1',
            'pkg/utils',
        ]),
    ],
)

docker_build_with_restart(
    'ghcr.io/tonedefdev/opendepot/version-controller',
    '.',
    dockerfile='tilt/Dockerfile.go',
    target='version-dev',
    only=['tilt/Dockerfile.go', 'services/version', 'api/v1alpha1', 'pkg/github', 'pkg/registry', 'pkg/storage', 'pkg/hclschema', 'pkg/utils', 'pkg/agentspec', 'pkg/archive', 'pkg/jev', 'pkg/mcp', 'pkg/oci', 'pkg/ocibuild', 'pkg/signing'],
    ignore=go_image_ignores,
    entrypoint=['/workspace/bin/version-controller'],
    live_update=[
        fall_back_on([
            'api/v1alpha1/go.mod',
            'api/v1alpha1/go.sum',
            'pkg/github/go.mod',
            'pkg/github/go.sum',
            'pkg/registry/go.mod',
            'pkg/storage/go.mod',
            'pkg/storage/go.sum',
            'pkg/hclschema/go.mod',
            'pkg/hclschema/go.sum',
            'pkg/utils/go.mod',
            'pkg/utils/go.sum',
            'pkg/agentspec/go.mod',
            'pkg/agentspec/go.sum',
            'pkg/archive/go.mod',
            'pkg/jev/go.mod',
            'pkg/mcp/go.mod',
            'pkg/mcp/go.sum',
            'pkg/oci/go.mod',
            'pkg/oci/go.sum',
            'pkg/ocibuild/go.mod',
            'pkg/ocibuild/go.sum',
            'pkg/signing/go.mod',
            'pkg/signing/go.sum',
            'services/version/go.mod',
            'services/version/go.sum',
            'tilt/Dockerfile.go',
        ]),
        sync('services/version', '/workspace/services/version'),
        sync('api/v1alpha1', '/workspace/api/v1alpha1'),
        sync('pkg/github', '/workspace/pkg/github'),
        sync('pkg/registry', '/workspace/pkg/registry'),
        sync('pkg/storage', '/workspace/pkg/storage'),
        sync('pkg/hclschema', '/workspace/pkg/hclschema'),
        sync('pkg/utils', '/workspace/pkg/utils'),
        sync('pkg/agentspec', '/workspace/pkg/agentspec'),
        sync('pkg/archive', '/workspace/pkg/archive'),
        sync('pkg/jev', '/workspace/pkg/jev'),
        sync('pkg/mcp', '/workspace/pkg/mcp'),
        sync('pkg/oci', '/workspace/pkg/oci'),
        sync('pkg/ocibuild', '/workspace/pkg/ocibuild'),
        sync('pkg/signing', '/workspace/pkg/signing'),
        # The token-refresh-helper sidecar shares this image with a 32Mi memory and 10m CPU limit, so it cannot run go build. It keeps the binary it started with.
        run('if grep -q -e token-refresh-helper /proc/1/cmdline; then exit 0; fi && cd /workspace/services/version && CGO_ENABLED=0 go build -o /workspace/bin/version-controller ./cmd', trigger=[
            'services/version',
            'api/v1alpha1',
            'pkg/github',
            'pkg/registry',
            'pkg/storage',
            'pkg/hclschema',
            'pkg/utils',
            'pkg/agentspec',
            'pkg/archive',
            'pkg/jev',
            'pkg/mcp',
            'pkg/oci',
            'pkg/ocibuild',
            'pkg/signing',
        ]),
    ],
)

docker_build(
    'ghcr.io/tonedefdev/opendepot/ui',
    'services/ui',
    dockerfile='services/ui/Dockerfile.dev',
    live_update=[
        sync('services/ui/src', '/app/src'),
        sync('services/ui/public', '/app/public'),
    ],
    ignore=['.next', 'node_modules', 'coverage'],
)

docker_build(
    'ghcr.io/tonedefdev/opendepot/dex',
    '.',
    dockerfile='tilt/Dockerfile.dex',
    only=[
        'tilt/Dockerfile.dex',
        'tilt/dex-web-overrides',
        'services/ui/public/img/opendepot_white.svg',
        'services/ui/public/img/opendepot_icon.svg',
        'services/ui/public/fonts',
    ],
)

opendepot_yaml = helm(
    'chart/opendepot',
    name='opendepot',
    namespace='opendepot-system',
    skip_crds=True,
    values=['tilt/values.yaml', 'tilt/.generated/values.yaml'],
)
server_rbac_yaml, opendepot_yaml = filter_yaml(
    opendepot_yaml,
    name='^(server|server-role|server-role-binding)$',
    kind='^(ServiceAccount|ClusterRole|ClusterRoleBinding|Role|RoleBinding)$',
)
trivy_cache_yaml, opendepot_yaml = filter_yaml(
    opendepot_yaml,
    name='^opendepot-trivy-cache$',
    kind='persistentvolumeclaim',
)
k8s_yaml(server_rbac_yaml)
k8s_yaml(opendepot_yaml)
k8s_yaml(trivy_cache_yaml)

local_resource(
    'dev-tls',
    cmd='tilt/scripts/dev-tls.sh',
    deps=['tilt/scripts/dev-tls.sh'],
    labels=['infrastructure'],
)

local_resource(
    'prometheus-operator-crds',
    cmd='set -- chart/opendepot/charts/kube-prometheus-stack-*.tgz; if [ "$#" -ne 1 ] || [ ! -f "$1" ]; then echo "expected exactly one kube-prometheus-stack chart archive" >&2; exit 1; fi; for crd in crd-alertmanagerconfigs.yaml crd-alertmanagers.yaml crd-podmonitors.yaml crd-probes.yaml crd-prometheusagents.yaml crd-prometheuses.yaml crd-prometheusrules.yaml crd-scrapeconfigs.yaml crd-servicemonitors.yaml crd-thanosrulers.yaml; do tar -xOzf "$1" kube-prometheus-stack/charts/crds/crds/$crd | kubectl apply --server-side --force-conflicts -f -; done',
    deps=['chart/opendepot/charts'],
    labels=['infrastructure'],
)
local_resource(
    'opendepot-crds',
    cmd='kubectl apply --server-side --force-conflicts -f chart/opendepot/crds',
    deps=['chart/opendepot/crds'],
    labels=['infrastructure'],
)
local_resource(
    'ui-serviceaccount',
    cmd='kubectl create serviceaccount ui --namespace opendepot-system --dry-run=client -o yaml | kubectl apply -f -',
    labels=['infrastructure'],
)

k8s_resource('opendepot-dex', labels=['infrastructure'])
k8s_resource('opendepot-monitoring-operator', resource_deps=['prometheus-operator-crds'], labels=['infrastructure'])
k8s_resource(new_name='server-rbac', objects=['server:ServiceAccount:opendepot-system', 'server-role:ClusterRole', 'server-role-binding:ClusterRoleBinding'], labels=['infrastructure'])
k8s_resource('server', resource_deps=['opendepot-dex', 'dev-tls', 'server-rbac'], labels=['backend'])
k8s_resource('iac-controller', resource_deps=['server', 'opendepot-crds'], labels=['backend'])
k8s_resource('agent-controller', resource_deps=['server', 'opendepot-crds'], labels=['backend'])
k8s_resource('oci-controller', resource_deps=['server', 'opendepot-crds'], labels=['backend'])
k8s_resource('depot-controller', resource_deps=['server', 'opendepot-crds'], labels=['backend'])
k8s_resource(new_name='trivy-cache', objects=['opendepot-trivy-cache:PersistentVolumeClaim:opendepot-system'], labels=['infrastructure'])
k8s_resource('version-controller', resource_deps=['server', 'opendepot-crds'], labels=['backend'])
k8s_resource(
    'ui',
    resource_deps=['server', 'ui-serviceaccount'],
    port_forwards=[port_forward(8080, 8080, name='Registry HTTP (no OIDC)')],
    links=[link('https://opendepot.localtest.me:8443', 'OpenDepot UI')],
    labels=['frontend'],
)

local_resource(
    'seed-sample-resources',
    cmd='tilt/scripts/seed-resources.sh',
    resource_deps=['iac-controller', 'agent-controller', 'version-controller'],
    auto_init=False,
    labels=['controls'],
)
local_resource(
    'clear-sample-resources',
    cmd='tilt/scripts/clear-resources.sh',
    auto_init=False,
    labels=['controls'],
)
local_resource(
    'seed-trivy-db',
    cmd='tilt/scripts/refresh-trivy.sh',
    resource_deps=['version-controller'],
    labels=['infrastructure'],
)
local_resource(
    'refresh-trivy-db',
    cmd='tilt/scripts/refresh-trivy.sh',
    resource_deps=['version-controller'],
    auto_init=False,
    labels=['controls'],
)
local_resource(
    'docs',
    serve_cmd='mkdocs serve -a localhost:8000',
    deps=['docs', 'mkdocs.yml', 'requirements.txt'],
    links=[link('http://localhost:8000/docs/', 'Docs')],
    labels=['frontend'],
)
local_resource(
    'provider-mirror-tls',
    serve_cmd='tilt/scripts/provider-mirror-proxy.sh',
    resource_deps=['ui', 'dev-tls'],
    links=[link('https://opendepot.localtest.me:8443', 'Provider Mirror TLS Proxy')],
    labels=['controls'],
)
local_resource(
    'cleanup-images',
    cmd='tilt/scripts/cleanup-images.sh',
    auto_init=False,
    labels=['controls'],
)
local_resource(
    'reset-cluster',
    cmd='tilt/scripts/reset-cluster.sh',
    auto_init=False,
    labels=['controls'],
)