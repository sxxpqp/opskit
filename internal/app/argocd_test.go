package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArgoCDInstall(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", "")
	t.Setenv("ARGOCD_MANIFEST_URL", "https://example.com/argocd.yaml")
	code, err, output := workflowRun(t, "argocd", "install", "--dry-run")
	if code != 0 || err != nil || !strings.Contains(output, "https://example.com/argocd.yaml") {
		t.Fatal(code, err, output)
	}

	dir := fakeTools(t)
	t.Setenv("OPSKIT_FAKE_CURRENT_CONTEXT", "argocd-test")
	manifest := filepath.Join(dir, "argocd.yaml")
	if err := os.WriteFile(manifest, []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: argocd-cm\n"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"argocd", "install", "--manifest", manifest}
	t.Setenv("OPSKIT_FAKE_K8S", "v1.32.0")
	if code, err, _ := workflowRun(t, args...); code == 0 || err == nil {
		t.Fatal("unsupported server accepted", code, err)
	}
	t.Setenv("OPSKIT_FAKE_K8S", "v1.28.15")
	if code, err, output := workflowRun(t, args...); code != 0 || err != nil {
		t.Fatal(code, err, output)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "events"))
	if err != nil {
		t.Fatal(err)
	}
	events := string(raw)
	for _, want := range []string{"--context argocd-test", "create namespace argocd", "apply --server-side -f", "rollout status statefulset/argocd-application-controller"} {
		if !strings.Contains(events, want) {
			t.Fatalf("missing %q in %s", want, events)
		}
	}
	if strings.Count(events, "apply --server-side -f") != 1 {
		t.Fatal("unsupported server reached apply", events)
	}
}
