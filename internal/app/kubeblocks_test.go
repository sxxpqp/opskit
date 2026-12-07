package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestKubeBlocksPreviewOffline(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	for _, action := range []string{"install", "deploy", "status"} {
		code, err, output := workflowRun(t, "kubeblocks", action, "--dry-run")
		if code != 0 || err != nil || !strings.Contains(output, "allow_colocation=false") {
			t.Fatal(code, err, output)
		}
		if action == "install" {
			for _, asset := range []string{"kubeblocks-1.0.2.tgz", "kubeblocks_crds.yaml", "minio-1.0.2.tgz"} {
				found := false
				for _, line := range strings.Split(output, "\n") {
					found = found || (strings.Contains(line, "/repository/raw-github/") && strings.HasSuffix(line, "/"+asset))
				}
				if !found {
					t.Fatalf("missing configured Nexus source for %s: %s", asset, output)
				}
			}
		}
	}
}
func TestKubeBlocksProtectionAndOwnership(t *testing.T) {
	for _, engine := range []string{"mysql", "redis", "minio"} {
		c, err := kubeBlocksDefaults(kubeBlocksSettings{Engine: engine})
		if err != nil {
			t.Fatal(err)
		}
		c.StorageClass = "original-storage"
		raw, err := renderKubeBlocks(c)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "password:") || !strings.Contains(string(raw), "DoNotTerminate") || !strings.Contains(string(raw), "requiredDuringSchedulingIgnoredDuringExecution") {
			t.Fatal(string(raw))
		}
		var obj map[string]any
		if err = yaml.Unmarshal(raw, &obj); err != nil {
			t.Fatal(err)
		}
		actual, _ := json.Marshal(obj)
		if storage, err := kubeBlocksStoredStorageClass(actual, engine); err != nil || storage != c.StorageClass {
			t.Fatal(engine, storage, err)
		}
		if err = kubeBlocksOwned(actual, raw); err != nil {
			t.Fatal(err)
		}
		obj["spec"].(map[string]any)["terminationPolicy"] = "Delete"
		actual, _ = json.Marshal(obj)
		if err = kubeBlocksOwned(actual, raw); err == nil {
			t.Fatal("accepted external destructive policy change")
		}
		delete(obj["metadata"].(map[string]any), "labels")
		actual, _ = json.Marshal(obj)
		if err = kubeBlocksOwned(actual, raw); err == nil {
			t.Fatal("adopted unmanaged cluster")
		}
	}
}
func TestKubeBlocksRejectsInsufficientNodes(t *testing.T) {
	c, err := kubeBlocksDefaults(kubeBlocksSettings{})
	if err != nil {
		t.Fatal(err)
	}
	kube := func(args ...string) ([]byte, error) {
		if args[1] == "nodes" {
			return []byte(`{"items":[{"metadata":{"labels":{"kubernetes.io/os":"linux"}},"spec":{},"status":{"conditions":[{"type":"Ready","status":"True"}]}},{"metadata":{"labels":{"kubernetes.io/os":"linux"}},"spec":{"taints":[{"effect":"NoSchedule"}]},"status":{"conditions":[{"type":"Ready","status":"True"}]}}]}`), nil
		}
		return []byte("present"), nil
	}
	if err = preflightKubeBlocks(kube, c); err == nil {
		t.Fatal("accepted one usable node as HA")
	}
	c.AllowColocation = true
	if err = preflightKubeBlocks(kube, c); err != nil {
		t.Fatal(err)
	}
	kube = func(...string) ([]byte, error) { return nil, errors.New("forbidden") }
	if err = preflightKubeBlocks(kube, c); err == nil {
		t.Fatal("ignored preflight error")
	}
}
func TestKubeBlocksCRDValidation(t *testing.T) {
	f := filepath.Join(t.TempDir(), "crds.yaml")
	for _, raw := range []string{"apiVersion: v1\nkind: Secret\nmetadata:\n  name: unexpected\n", "apiVersion: apiextensions.k8s.io/v1\nkind: CustomResourceDefinition\nmetadata:\n  name: other.example.org\nspec:\n  group: example.org\n"} {
		if err := os.WriteFile(f, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if err := validateKubeBlocksCRDs(f); err == nil {
			t.Fatal("accepted unrelated or incomplete manifest")
		}
	}
}

func TestKubeBlocksDefaultStorageClassAndOfflineRender(t *testing.T) {
	kube := func(args ...string) ([]byte, error) {
		if strings.Join(args, " ") != "get storageclasses -o json" {
			t.Fatal(args)
		}
		return []byte(`{"items":[
			{"metadata":{"name":"old","creationTimestamp":"2026-01-01T00:00:00Z","annotations":{"storageclass.kubernetes.io/is-default-class":"true"}}},
			{"metadata":{"name":"newer","creationTimestamp":"2026-03-01T00:00:00Z","annotations":{"storageclass.beta.kubernetes.io/is-default-class":"true"}}},
			{"metadata":{"name":"nondefault","creationTimestamp":"2026-04-01T00:00:00Z"}}
		]}`), nil
	}
	if got, err := defaultKubeBlocksStorageClass(kube); got != "newer" || err != nil {
		t.Fatal(got, err)
	}
	if _, err := defaultKubeBlocksStorageClass(func(...string) ([]byte, error) { return []byte(`{"items":[]}`), nil }); err == nil || !strings.Contains(err.Error(), "--storage-class") {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	code, err, out := workflowRun(t, "kubeblocks", "render")
	if code != 0 || err != nil || strings.Contains(out, "storageClassName") {
		t.Fatal(code, err, out)
	}
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(cfg, []byte("schema_version: 1\nkubeblocks:\n  storage_class: yaml-class\n"), 0600); err != nil {
		t.Fatal(err)
	}
	code, err, out = workflowRun(t, "kubeblocks", "render", "--config", cfg, "--storage-class", "manual-class")
	if code != 0 || err != nil || !strings.Contains(out, "storageClassName: manual-class") || strings.Contains(out, "yaml-class") {
		t.Fatal(code, err, out)
	}
}

func TestKubeBlocksInstallChecksAllReleasesWithHelm3And4(t *testing.T) {
	t.Chdir(t.TempDir())
	dir := fakeTools(t)
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	kubectl, err := os.ReadFile(filepath.Join(dir, "kubectl"+suffix))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "helm"+suffix), kubectl, 0755); err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"v3.18.6", "v4.0.0"} {
		t.Run(version, func(t *testing.T) {
			t.Setenv("OPSKIT_FAKE_HELM_VERSION", version)
			code, err, out := workflowRun(t, "kubeblocks", "install", "--context", "target")
			if code == 0 || err == nil || !strings.Contains(err.Error(), "已有 KubeBlocks Helm Release") {
				t.Fatal(code, err, out)
			}
		})
	}
}

func TestKubeBlocksCreatesMissingNamespaceAfterStorageChecks(t *testing.T) {
	t.Chdir(t.TempDir())
	dir := fakeTools(t)
	t.Setenv("OPSKIT_FAKE_KUBEBLOCKS_DEPLOY", "1")
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(cfg, []byte("schema_version: 1\nkubeblocks:\n  allow_colocation: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	code, err, out := workflowRun(t, "kubeblocks", "deploy", "--config", cfg, "--context", "target")
	if code == 0 || err == nil || !strings.Contains(err.Error(), "fixture stopped at server dry-run") {
		t.Fatal(code, err, out)
	}
	record, err := os.ReadFile(filepath.Join(dir, "events"))
	if err != nil {
		t.Fatal(err)
	}
	check := strings.Index(string(record), "get storageclass local-path")
	create := strings.Index(string(record), "create namespace middleware")
	if check < 0 || create <= check {
		t.Fatal(string(record))
	}
	raw, err := os.ReadFile(filepath.Join(dir, "kubeblocks.yaml"))
	if err != nil || !strings.Contains(string(raw), "storageClassName: local-path") {
		t.Fatal(err, string(raw))
	}
}

func TestKubeBlocksDownloadHidesSignedRedirect(t *testing.T) {
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://127.0.0.1:0/operator.tgz?sig=secret-fixture", http.StatusFound)
	}))
	defer source.Close()
	_, _, err := kubeBlocksArtifactFile(context.Background(), kubeBlocksArtifact{URL: source.URL}, "", t.TempDir(), "operator.tgz")
	if err == nil || strings.Contains(err.Error(), "secret-fixture") || !strings.Contains(err.Error(), "operator.tgz") {
		t.Fatal(err)
	}
}
