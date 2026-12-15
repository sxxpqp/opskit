package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCiliumWorkflowPlans(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"kind", "create", "--cni", "cilium", "--version", "v1.35.0", "--dry-run"}, []string{"disableDefaultCNI: true", "kubeProxyMode: none"}},
		{[]string{"cilium", "install", "--kubeconfig", "test.conf", "--api-host", "test-control-plane", "--dry-run"}, []string{"cilium-helm", "test-control-plane", "kubeProxyReplacement=true", "ingressController.enabled=true", "ingressController.loadbalancerMode=shared", "ingressController.service.type=NodePort"}},
		{[]string{"cilium", "enable", "gateway", "--kubeconfig", "test.conf", "--dry-run"}, []string{"gatewayAPI.enabled", "standard-install.yaml"}},
	} {
		var out bytes.Buffer
		code, err := Run(context.Background(), tc.args, &out, &out, "dev")
		if code != 0 || err != nil {
			t.Fatalf("%v: %d %v\n%s", tc.args, code, err, &out)
		}
		for _, want := range tc.want {
			if !strings.Contains(out.String(), want) {
				t.Fatalf("%v missing %q:\n%s", tc.args, want, &out)
			}
		}
	}
}

func TestCiliumKindInstallAndEnableIngress(t *testing.T) {
	dir := fakeTools(t, "helm")
	t.Chdir(t.TempDir())
	t.Setenv("OPSKIT_FAKE_CILIUM", "new")
	kubeconfig := filepath.Join(dir, "lab.conf")
	for _, args := range [][]string{
		{"kind", "create", "--cni", "cilium", "--version", "v1.35.0", "--name", "cilium-lab", "--kubeconfig", kubeconfig},
		{"cilium", "install", "--api-host", "cilium-lab-control-plane", "--kubeconfig", kubeconfig},
		{"cilium", "enable", "ingress", "--kubeconfig", kubeconfig},
	} {
		var out bytes.Buffer
		code, err := Run(context.Background(), args, &out, &out, "dev")
		if code != 0 || err != nil {
			t.Fatalf("%v: %d %v\n%s", args, code, err, &out)
		}
	}
	log, err := os.ReadFile(filepath.Join(dir, "events"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--retain --wait 0s", "helm install --namespace kube-system --kubeconfig " + kubeconfig + " --kube-context kind-cilium-lab", "helm upgrade --namespace kube-system", "--reuse-values --set ingressController.enabled=true"} {
		if !strings.Contains(string(log), want) {
			t.Fatalf("missing %q:\n%s", want, log)
		}
	}
	createLog, _, _ := strings.Cut(string(log), "helm install")
	if strings.Contains(createLog, "--for=condition=Ready") {
		t.Fatalf("kind waited for nodes before installing Cilium:\n%s", log)
	}
	t.Setenv("OPSKIT_FAKE_CILIUM", "existing")
	var out bytes.Buffer
	code, err := Run(context.Background(), []string{"cilium", "install", "--api-host", "cilium-lab-control-plane", "--kubeconfig", kubeconfig}, &out, &out, "dev")
	if code == 0 || err == nil || !strings.Contains(err.Error(), "kindnet") {
		t.Fatalf("existing CNI was not rejected: %d %v", code, err)
	}
}

func TestCiliumChecksPodCIDRsBeforeHelm(t *testing.T) {
	t.Chdir(t.TempDir())
	dir := fakeTools(t, "helm")
	t.Setenv("OPSKIT_FAKE_CILIUM", "new")
	for _, tc := range []struct{ nodes, want string }{
		{`{"items":[]}`, "节点"},
		{`{"items":[{"metadata":{"name":"cp"},"spec":{"podCIDR":"10.244.0.0/24"}},{"metadata":{"name":"worker"}}]}`, "worker"},
		{`{"items":[{"metadata":{"name":"bad"},"spec":{"podCIDRs":["10.0.0.0/24","invalid"]}}]}`, "bad"},
	} {
		t.Setenv("OPSKIT_FAKE_CILIUM_NODES", tc.nodes)
		code, err, out := workflowRun(t, "cilium", "install", "--api-host", "cp", "--context", "lab")
		if code == 0 || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: %d %v %s", tc.nodes, code, err, out)
		}
	}
	events, err := os.ReadFile(filepath.Join(dir, "events"))
	if err != nil || strings.Contains(string(events), "helm install") || !strings.Contains(string(events), "--context lab get nodes") {
		t.Fatalf("expected read-only checks on lab: %v\n%s", err, events)
	}
	t.Setenv("OPSKIT_FAKE_CILIUM_NODES", `{"items":[{"metadata":{"name":"dual"},"spec":{"podCIDRs":["10.244.0.0/24","fd00:1::/64"]}}]}`)
	if code, err, out := workflowRun(t, "cilium", "install", "--api-host", "cp", "--context", "lab"); code != 0 || err != nil {
		t.Fatal(code, err, out)
	}
}

func TestCiliumLocalValues(t *testing.T) {
	root := physicalTempDir(t)
	t.Chdir(root)
	t.Setenv("PATH", "")
	if err := os.WriteFile("opskit.yaml", []byte("schema_version: 1\ncilium:\n  values: custom.yaml\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"custom.yaml", "override.yaml"} {
		if err := os.WriteFile(name, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"cilium", "install", "--api-host", "cp", "--dry-run"}
	code, err, out := workflowRun(t, args...)
	if code != 0 || err != nil || !strings.Contains(out, "--values "+filepath.Join(root, "custom.yaml")) {
		t.Fatal(code, err, out)
	}
	code, err, out = workflowRun(t, append(args, "--values", "override.yaml")...)
	if code != 0 || err != nil || !strings.Contains(out, "--values override.yaml") {
		t.Fatal(code, err, out)
	}
	for _, invalid := range []string{"missing.yaml", ".", "https://user:secret@example.invalid/values.yaml"} {
		code, err, out := workflowRun(t, append(args, "--values", invalid)...)
		if code != 2 || err == nil || strings.Contains(err.Error()+out, "secret") {
			t.Fatalf("invalid values file not rejected cleanly: %d %v %s", code, err, out)
		}
	}
}

func TestCiliumAPIEndpoint(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, host := range []string{"cp.lab", "192.0.2.10", "2001:db8::1", "::1"} {
		code, err, plan := workflowRun(t, "cilium", "install", "--dry-run", "--api-host", host, "--api-port", "06443")
		if code != 0 || err != nil || !strings.Contains(plan, "k8sServiceHost="+host+" --set k8sServicePort=6443,") {
			t.Fatal(code, err, plan)
		}
	}
	for _, tc := range []struct{ host, port string }{
		{"cp:6443", "6443"}, {"bad..host", "443"}, {"192.0.2.300", "443"}, {"cp", "0"}, {"cp", "65536"},
	} {
		code, err, plan := workflowRun(t, "cilium", "install", "--dry-run", "--api-host", tc.host, "--api-port", tc.port)
		if code != 2 || err == nil {
			t.Fatal(tc, code, err, plan)
		}
	}
}

func TestCiliumServerVersionBoundary(t *testing.T) {
	for _, tc := range []struct {
		version string
		want    bool
	}{
		{"v1.24.0", true},
		{"v1.24.17", true},
		{"v1.24.0+k3s1", true},
		{"v1.25.0-rc.1", true},
		{"v1.32.9", true},
		{"v1.36.1", true},
		{"v2.0.0", true},
		{"v1.23.17", false},
		{"v1.21.0", false},
		{"v1.24", false},
		{"v1.24.0.1", false},
		{"1.24.0", false},
		{"", false},
	} {
		if got := ciliumServerVersionOK(tc.version); got != tc.want {
			t.Fatalf("ciliumServerVersionOK(%q) = %v, want %v", tc.version, got, tc.want)
		}
	}
}

func TestGatewayCRDNamesSkipsAdmissionPolicy(t *testing.T) {
	manifest := []byte(`apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: gateways.gateway.networking.k8s.io
spec:
  group: gateway.networking.k8s.io
---
apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingAdmissionPolicy
metadata:
  name: safe-upgrades.gateway.networking.k8s.io
spec:
  failurePolicy: Fail
---
apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingAdmissionPolicyBinding
metadata:
  name: safe-upgrades.gateway.networking.k8s.io
---
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: httproutes.gateway.networking.k8s.io
`)
	names, err := gatewayCRDNames(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(names, ",") != "gateways.gateway.networking.k8s.io,httproutes.gateway.networking.k8s.io" {
		t.Fatalf("unexpected CRD names: %v", names)
	}
	if _, err := gatewayCRDNames([]byte("kind: ValidatingAdmissionPolicy\nmetadata:\n  name: x\n")); err == nil {
		t.Fatal("manifest without CRD was accepted")
	}
}

func TestSplitGatewayManifestSeparatesCRDs(t *testing.T) {
	manifest := []byte(`apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: gateways.gateway.networking.k8s.io
---
apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingAdmissionPolicy
metadata:
  name: safe-upgrades.gateway.networking.k8s.io
---
apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingAdmissionPolicyBinding
metadata:
  name: safe-upgrades.gateway.networking.k8s.io
---
# trailing comment
`)
	crds, others, err := splitGatewayManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	names, err := gatewayCRDNames(crds)
	if err != nil || strings.Join(names, ",") != "gateways.gateway.networking.k8s.io" {
		t.Fatalf("unexpected CRDs: %v %v", names, err)
	}
	if len(others) != 2 || others[0].kind != "ValidatingAdmissionPolicy" || others[1].kind != "ValidatingAdmissionPolicyBinding" {
		t.Fatalf("unexpected extra docs: %v", others)
	}
	if !strings.Contains(string(others[0].body), "safe-upgrades.gateway.networking.k8s.io") {
		t.Fatalf("extra doc body lost: %q", others[0].body)
	}
	if _, _, err := splitGatewayManifest([]byte("kind: ValidatingAdmissionPolicy\nmetadata:\n  name: x\n")); err == nil {
		t.Fatal("manifest without CRD was accepted")
	}
}

func TestKubernetesMinorAtLeast(t *testing.T) {
	for _, tc := range []struct {
		version string
		want    bool
	}{
		{"v1.24.7", false},
		{"v1.25.16", false},
		{"v1.26.0", true},
		{"v1.33.4", true},
		{"v1.26.0-rc.1", true},
		{"v2.0.0", true},
		{"", false},
	} {
		if got := kubernetesMinorAtLeast(tc.version, 26); got != tc.want {
			t.Fatalf("kubernetesMinorAtLeast(%q, 26) = %v, want %v", tc.version, got, tc.want)
		}
	}
}

func TestEnsureCiliumGatewayClass(t *testing.T) {
	existing := func(...string) ([]byte, error) { return []byte("gatewayclass.gateway.networking.k8s.io/cilium"), nil }
	var applied []byte
	apply := func(body []byte) error { applied = body; return nil }
	var out bytes.Buffer
	if err := ensureCiliumGatewayClass(existing, apply, &out); err != nil || applied != nil {
		t.Fatalf("existing GatewayClass was reapplied: %v", err)
	}
	missing := func(...string) ([]byte, error) {
		return nil, errors.New(`Error from server (NotFound): gatewayclasses.gateway.networking.k8s.io "cilium" not found`)
	}
	if err := ensureCiliumGatewayClass(missing, apply, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(applied), "kind: GatewayClass") || !strings.Contains(string(applied), "io.cilium/gateway-controller") {
		t.Fatalf("unexpected GatewayClass manifest: %q", applied)
	}
	broken := func(...string) ([]byte, error) { return nil, errors.New("connection refused") }
	if err := ensureCiliumGatewayClass(broken, apply, &out); err == nil {
		t.Fatal("unexpected kubectl error was ignored")
	}
}
