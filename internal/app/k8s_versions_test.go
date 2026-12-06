package app

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	templates "github.com/sxxpqp/opskit"
)

func TestClusterComponentDefaults(t *testing.T) {
	for _, tc := range []struct{ kube, cri string }{
		{"v1.24.7", "v1.24.2"}, {"v1.25.16", "v1.25.0"}, {"v1.26.15", "v1.26.1"},
		{"v1.27.16", "v1.27.1"}, {"v1.28.15", "v1.28.0"}, {"v1.29.10", "v1.29.0"}, {"v1.30.0", "v1.30.1"},
	} {
		var c clusterSettings
		c.Kubernetes.Version = tc.kube
		if err := applyClusterComponentDefaults(&c); err != nil {
			t.Fatal(err)
		}
		wantContainerd, wantRunc, wantDocker := "v1.7.28", "v1.3.3", "v28.5.2"
		if mustMinor(t, tc.kube) >= 30 {
			wantContainerd, wantRunc, wantDocker = "v2.2.6", "v1.3.6", "v29.6.2"
		}
		if c.CRITools.Version != tc.cri || c.Containerd.Version != wantContainerd || c.Runc.Version != wantRunc || c.Docker.Version != wantDocker || c.CNIPlugins.Version != "v1.9.1" || c.CRIDockerd.Version != "v0.4.7" {
			t.Fatalf("bad profile: %+v", c)
		}
		if err := checkKubeadmContainerd(mustMinor(t, tc.kube), c.Containerd.Version); err != nil {
			t.Fatal(err)
		}
	}
	var c clusterSettings
	c.Kubernetes.Version = "v1.24.7"
	c.Containerd.Version = "v2.1.3"
	if err := applyClusterComponentDefaults(&c); err != nil {
		t.Fatal(err)
	}
	if c.Containerd.Version != "v2.1.3" {
		t.Fatal("explicit version overridden")
	}
	c.Kubernetes.Version = "v1.31.0"
	if err := applyClusterComponentDefaults(&c); err == nil {
		t.Fatal("unsupported Kubernetes accepted")
	}
}
func TestClusterComponentDefaultsFollowConfiguredContainerd(t *testing.T) {
	var c clusterSettings
	c.Kubernetes.Version = "v1.30.0"
	c.Containerd.Version = "v1.7.28"
	if err := applyClusterComponentDefaults(&c); err != nil {
		t.Fatal(err)
	}
	if c.Runc.Version != "v1.3.3" || c.CNIPlugins.Version != "v1.9.1" {
		t.Fatalf("wrong companions: runc=%s, CNI plugins=%s", c.Runc.Version, c.CNIPlugins.Version)
	}
}

func mustMinor(t *testing.T, version string) int {
	t.Helper()
	m, err := kubeadmMinor(version)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestClusterComponentDefaultsCLIOverride(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, templates.ConfigTemplate, 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"k8s", "create", "--config", path, "--version", "v1.28.15", "--dry-run"},
		{"kubeadm", "install", "--config", path, "--version", "v1.28.15", "--dry-run"},
	} {
		var out bytes.Buffer
		code, err := Run(context.Background(), args, &out, io.Discard, "test")
		if code != 0 || err != nil || !strings.Contains(out.String(), "v1.28.0") {
			t.Fatalf("%v: %d %v %s", args, code, err, out.String())
		}
	}
}

func TestKubernetesContainerdCompatibilityAcrossCommands(t *testing.T) {
	path := filepath.Join(t.TempDir(), "worker.yaml")
	for _, tc := range []struct {
		name       string
		kubernetes string
		containerd string
		want       string
		compatible bool
	}{
		{"1.24 rejects containerd 2", "v1.24.7", "v2.2.6", "", false},
		{"1.26 rejects old containerd 1.6 patch", "v1.26.0", "v1.6.14", "", false},
		{"1.24 defaults to containerd 1.7", "v1.24.7", "", "1.7.28", true},
		{"1.30 defaults to containerd 2.2", "v1.30.0", "", "2.2.6", true},
		{"1.30 accepts permitted explicit override", "v1.30.0", "v1.7.28", "1.7.28", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := "schema_version: 1\nk8s:\n  kubernetes:\n    version: " + tc.kubernetes + "\n    containerManager: containerd\n"
			if tc.containerd != "" {
				config += "  containerd: {version: " + tc.containerd + "}\n"
			}
			if err := os.WriteFile(path, []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
			for _, command := range [][]string{
				{"k8s", "download", "--components", "containerd"},
				{"containerd", "install"},
				{"kubeadm", "init", "--advertise-address", "192.168.10.10"},
			} {
				args := append(command, "--config", path, "--dry-run")
				code, err, out := workflowRun(t, args...)
				if !tc.compatible {
					if code != 2 || err == nil || !strings.Contains(err.Error(), "containerd "+tc.containerd) || !strings.Contains(err.Error(), "Kubernetes") {
						t.Fatalf("%v: %d %v %s", args, code, err, out)
					}
				} else if code != 0 || err != nil || (command[0] != "kubeadm" && !strings.Contains(out, tc.want)) {
					t.Fatalf("%v: %d %v %s", args, code, err, out)
				}
			}
		})
	}
}
