package app

import (
	"bytes"
	"context"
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
		{[]string{"cilium", "install", "--kubeconfig", "test.conf", "--api-host", "test-control-plane", "--dry-run"}, []string{"cilium-helm", "test-control-plane", "kubeProxyReplacement=true"}},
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
