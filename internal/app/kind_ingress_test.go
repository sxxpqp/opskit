package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"
	"gopkg.in/yaml.v3"
)

func TestKindIngressPortMappings(t *testing.T) {
	for _, custom := range []bool{false, true} {
		f := pflag.NewFlagSet("kind", pflag.ContinueOnError)
		o := clusterFlags(f)
		var cfg fileConfig
		if custom {
			cfg.Kind.HTTPPort = 8080
			cfg.Kind.HTTPSPort = 8443
			cfg.Kind.ConsolePort = 30881
			if err := f.Parse([]string{"--http-port", "18080"}); err != nil {
				t.Fatal(err)
			}
		}
		if err := applyClusterConfig(f, o, cfg); err != nil {
			t.Fatal(err)
		}
		b, err := renderKind(*o, true)
		if err != nil {
			t.Fatal(err)
		}
		var cluster struct {
			Nodes []struct {
				Role    string   `yaml:"role"`
				Patches []string `yaml:"kubeadmConfigPatches"`
				Ports   []struct {
					Container int    `yaml:"containerPort"`
					Host      int    `yaml:"hostPort"`
					Listen    string `yaml:"listenAddress"`
					Protocol  string `yaml:"protocol"`
				} `yaml:"extraPortMappings"`
			} `yaml:"nodes"`
		}
		if err = yaml.Unmarshal(b, &cluster); err != nil {
			t.Fatal(err)
		}
		if len(cluster.Nodes) != 3 || cluster.Nodes[0].Role != "control-plane" || len(cluster.Nodes[0].Patches) != 1 || !strings.Contains(cluster.Nodes[0].Patches[0], "kind: InitConfiguration\nnodeRegistration:\n  kubeletExtraArgs:\n    node-labels: \"ingress-ready=true\"") {
			t.Fatal(string(b))
		}
		expected := map[int]int{80: 80, 443: 443, 30880: 30880}
		if custom {
			expected = map[int]int{80: 18080, 443: 8443, 30880: 30881}
		}
		if len(cluster.Nodes[0].Ports) != 3 {
			t.Fatal(string(b))
		}
		for _, p := range cluster.Nodes[0].Ports {
			listen := "0.0.0.0"
			if expected[p.Container] != p.Host || p.Listen != listen || p.Protocol != "TCP" {
				t.Fatal(string(b))
			}
			delete(expected, p.Container)
		}
		if len(expected) != 0 {
			t.Fatal("missing port mappings", expected)
		}
		for _, n := range cluster.Nodes[1:] {
			if len(n.Ports) != 0 {
				t.Fatal("worker should not duplicate host port bindings")
			}
		}
	}
}
func TestKindIngressRejectsInvalidPorts(t *testing.T) {
	for _, args := range [][]string{{"--http-port", "0"}, {"--https-port", "65536"}, {"--http-port", "443"}, {"--http-port", "30880"}, {"--https-port", "30880"}} {
		f := pflag.NewFlagSet("kind", pflag.ContinueOnError)
		o := clusterFlags(f)
		if err := f.Parse(args); err != nil {
			t.Fatal(err)
		}
		if err := applyClusterConfig(f, o, fileConfig{}); err == nil {
			t.Fatalf("accepted invalid or conflicting ports %v", args)
		}
	}
}

func TestKindIngressCreateVersionAndOptOut(t *testing.T) {
	t.Chdir(t.TempDir())
	base := []string{"kind", "create", "--dry-run"}
	code, err, _ := workflowRun(t, append(base, "--version", "v1.24.7", "--ingress-version", "v1.9.6")...)
	if code != 2 || err == nil || !strings.Contains(err.Error(), "适配 Kubernetes") {
		t.Fatal(code, err)
	}
	code, err, output := workflowRun(t, append(base, "--version", "v1.29.0", "--host-ip", "192.168.1.20", "--ingress-version", "v1.9.6", "--ingress-download-base", "https://nexus.example/repository/raw/")...)
	if code != 0 || err != nil || !strings.Contains(output, "https://nexus.example/repository/raw/kubernetes/ingress-nginx/controller-v1.9.6/deploy/static/provider/kind/deploy.yaml") {
		t.Fatal(code, err, output)
	}
	for _, expected := range []string{"kind: InitConfiguration", "kind: ClusterConfiguration", "apiServerAddress: 192.168.1.20"} {
		if !strings.Contains(output, expected) {
			t.Fatal(output)
		}
	}
	code, err, output = workflowRun(t, append(base, "--version", "v1.31.0", "--ingress=false")...)
	if code != 0 || err != nil || strings.Contains(output, "deploy.yaml") || strings.Contains(output, "kubeadmConfigPatches") {
		t.Fatal(code, err, output)
	}
}

func TestKindIngressVerifyConfigAndOverride(t *testing.T) {
	t.Chdir(t.TempDir())
	path := filepath.Join(t.TempDir(), "opskit.yaml")
	if err := os.WriteFile(path, []byte("schema_version: 1\nkind:\n  ingress:\n    verify: false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	base := []string{"kind", "create", "--config", path, "--dry-run"}
	code, err, out := workflowRun(t, base...)
	if code != 0 || err != nil || !strings.Contains(out, "HTTP/HTTPS 自动验证已关闭") {
		t.Fatal(code, err, out)
	}
	code, err, out = workflowRun(t, append(base, "--ingress-verify=true")...)
	if code != 0 || err != nil || !strings.Contains(out, "HTTP/HTTPS 自动验证已开启") {
		t.Fatal(code, err, out)
	}
	code, err, out = workflowRun(t, append(base, "--ingress=false", "--ingress-verify=true")...)
	if code != 0 || err != nil || strings.Contains(out, "自动验证已开启") {
		t.Fatal(code, err, out)
	}
}
