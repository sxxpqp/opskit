#!/usr/bin/env bash
set -Eeuo pipefail

if [[ "${OPSKIT_FULL_INSTALL_E2E:-}" != "1" ]]; then
  echo "Refusing unexpected real-install entrypoint" >&2
  exit 2
fi

umask 077
mkdir -p /artifacts/full-install
report=/artifacts/full-install
cfg=/tmp/opskit-real-install.yaml
# The test process runs as container root and creates mode 0600 logs. Grant
# the disposable GitHub-hosted runner read access to *reports only*; the SSH
# key, kubeconfig, YAML and kubeadm bootstrap files remain private.
make_reports_readable() {
  find "$report" -maxdepth 1 -type f \( -name '*.log' -o -name 'result.txt' \) -exec chmod 0644 {} +
}
trap make_reports_readable EXIT

if [[ ! -s /run/e2e/password || ! -s /run/e2e/id_ed25519 ]]; then
  echo "Ephemeral SSH credentials not initialized" >&2
  exit 1
fi
export OPSKIT_DOCKER_E2E_PASSWORD
OPSKIT_DOCKER_E2E_PASSWORD="$(cat /run/e2e/password)"

/usr/local/bin/opskit-e2e-generate-config   /etc/opskit/config.example.yaml "$cfg" | tee "$report/config-summary.log"

echo "Running REAL OpsKit k8s create --dry-run (STDOUT/STDERR are sanitized and labeled)..."
python3 /usr/local/bin/opskit-e2e-stream-log --run "$report/dry-run.log" \
  /usr/local/bin/opskit k8s create --config "$cfg" --dry-run

# A bounded experiment should reveal a failed CNI early enough to preserve
# useful diagnostic logs; do not turn an API/Calico failure into a pass.
install_timeout="${OPSKIT_INSTALL_E2E_TIMEOUT:-15m}"
if [[ ! "$install_timeout" =~ ^[1-9][0-9]*m$ ]]; then
  echo "OPSKIT_INSTALL_E2E_TIMEOUT must be a positive integer number of minutes" >&2
  exit 2
fi
# Exercise the real early-init failure/recovery path on the disposable node.
# A wrong API port leaves certificates, etcd and static Pods intact but
# prevents kubeadm from finishing wait-control-plane.
if [[ "${OPSKIT_ENDPOINT_RECOVERY_E2E:-0}" == "1" ]]; then
  broken_cfg=/tmp/opskit-real-install-wrong-endpoint.yaml
  python3 - "$cfg" "$broken_cfg" <<'PY'
import sys, yaml
with open(sys.argv[1], encoding="utf-8") as source:
    cfg = yaml.safe_load(source)
cfg["k8s"]["controlPlaneEndpoint"]["port"] = 6444
with open(sys.argv[2], "w", encoding="utf-8") as target:
    yaml.safe_dump(cfg, target, allow_unicode=True, sort_keys=False)
PY
  echo "Expecting kubeadm wait-control-plane to fail on incorrect API port 6444..."
  if python3 /usr/local/bin/opskit-e2e-stream-log --run "$report/expected-init-failure.log" \
      /usr/local/bin/opskit k8s create --config "$broken_cfg" --timeout "$install_timeout"; then
    echo "FAILED: wrong Endpoint unexpectedly initialized" | tee "$report/result.txt"
    exit 1
  fi
  if ! grep -Fq 'error execution phase wait-control-plane' "$report/expected-init-failure.log"; then
    echo "FAILED: initial run did not reach the expected wait-control-plane failure" | tee "$report/result.txt"
    exit 1
  fi
  echo "Retrying with the original correct Endpoint and existing state; no manual cleanup."
fi

echo "Running REAL OpsKit k8s create (downloads, runtime, kubeadm init, Calico; timeout=$install_timeout)..."
echo "Streaming separate redacted [STDOUT] and [STDERR] lines to CI and $report/install.log."
# Python owns the child process and reads stdout/stderr concurrently.
# Redaction precedes both console output and artifact writes; the Python
# process exits with the original installer's status, not a tee status.
set +e
python3 /usr/local/bin/opskit-e2e-stream-log --run "$report/install.log" \
  /usr/local/bin/opskit k8s create --config "$cfg" --timeout "$install_timeout"
status=$?
set -e

if [[ "$status" -ne 0 ]]; then
  printf 'FAILED: opskit k8s create exit code %s\n' "$status" | tee "$report/result.txt"
  exit "$status"
fi

if [[ "${OPSKIT_ENDPOINT_RECOVERY_E2E:-0}" == "1" ]] &&
   ! grep -Fq '恢复未完成的控制平面初始化' "$report/install.log"; then
  echo "FAILED: retry did not exercise the guarded init recovery path" | tee "$report/result.txt"
  exit 1
fi

kubeconfig=/tmp/opskit-real-install-output/kubeconfig
if [[ ! -s "$kubeconfig" ]]; then
  echo "Installer returned success but no kubeconfig exists" | tee "$report/result.txt"
  exit 1
fi

# Download and SHA-256 verify the official kubectl client independently.
arch="$(dpkg --print-architecture)"
base="$(python3 - "$cfg" "$arch" <<'PY'
import sys, yaml
with open(sys.argv[1], encoding="utf-8") as stream:
    cfg = yaml.safe_load(stream)
root = cfg["install"]["kubectl"]["download_base"].rstrip("/")
version = cfg["k8s"]["kubernetes"]["version"]
print(f"{root}/{version}/bin/linux/{sys.argv[2]}/kubectl")
PY
)"
curl --fail --location --silent --show-error --retry 3 "$base" -o /tmp/e2e-kubectl
curl --fail --location --silent --show-error --retry 3 "$base.sha256" -o /tmp/e2e-kubectl.sha256
printf '%s  %s\n' "$(tr -d ' \r\n' < /tmp/e2e-kubectl.sha256)" /tmp/e2e-kubectl | sha256sum --check
chmod 0755 /tmp/e2e-kubectl

echo "Verifying actual API /readyz, Node Ready, CoreDNS, and Calico..."
{
  /tmp/e2e-kubectl --kubeconfig "$kubeconfig" get --raw=/readyz
  /tmp/e2e-kubectl --kubeconfig "$kubeconfig" wait --for=condition=Ready node/master --timeout=5m
  /tmp/e2e-kubectl --kubeconfig "$kubeconfig" -n kube-system rollout status daemonset/calico-node --timeout=5m
  /tmp/e2e-kubectl --kubeconfig "$kubeconfig" -n kube-system rollout status deployment/coredns --timeout=5m
  /tmp/e2e-kubectl --kubeconfig "$kubeconfig" get nodes -o wide
  /tmp/e2e-kubectl --kubeconfig "$kubeconfig" get pods -A
} > "$report/verify.log" 2>&1 || {
  cat "$report/verify.log"
  echo "FAILED: Kubernetes post-install verification" | tee "$report/result.txt"
  exit 1
}

echo "PASS: OpsKit installed and verified Kubernetes on a new Linux systemd test container" | tee "$report/result.txt"
cat "$report/verify.log"
