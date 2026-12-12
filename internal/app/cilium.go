package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

type ciliumSettings struct {
	Version        string `yaml:"version"`
	ChartRepo      string `yaml:"chart_repo"`
	GatewayCRDsURL string `yaml:"gateway_crds_url"`
	APIHost        string `yaml:"api_host"`
	APIPort        string `yaml:"api_port"`
	Values         string `yaml:"values"`
}

var ciliumChartVersion = regexp.MustCompile(`^1\.20\.[0-9]+$`)
var ciliumAPIHost = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.:-]*$`)
var ciliumServerVersion = regexp.MustCompile(`^v1\.(33|34|35|36)\.[0-9]+([+-].*)?$`)

func newCiliumCommand(parent context.Context, action string, out, diag io.Writer) (*cobra.Command, error) {
	var defaults fileConfig
	if err := yamlClusterDefaults(&defaults); err != nil {
		return nil, err
	}
	cmd := &cobra.Command{Use: action}
	f := cmd.Flags()
	config := f.String("config", defaultConfigPath, "统一 YAML 配置")
	kubeconfig := f.String("kubeconfig", "", "目标 kubeconfig；留空使用 KUBECONFIG 或默认文件")
	clusterContext := f.String("context", "", "目标 context；默认使用 kubeconfig 当前 context")
	version := f.String("version", defaults.Cilium.Version, "Cilium 1.20.x Chart 版本，对应 cilium.version")
	repo := f.String("chart-repo", defaults.Cilium.ChartRepo, "Helm Proxy 仓库根地址，对应 cilium.chart_repo")
	wait := f.Duration("timeout", 10*time.Minute, "操作总超时")
	dryRun := f.Bool("dry-run", false, "预览配置，不访问集群或下载文件")
	var apiHost, apiPort, values, gatewayURL string
	if action == "install" {
		f.StringVar(&apiHost, "api-host", "", "所有节点可访问的 API Server 主机名或 IP，对应 cilium.api_host")
		f.StringVar(&apiPort, "api-port", defaults.Cilium.APIPort, "API Server 端口，对应 cilium.api_port")
		f.StringVar(&values, "values", "", "额外的 Helm values 文件，对应 cilium.values")
	} else {
		cmd.Use = "enable ingress|gateway"
		f.StringVar(&gatewayURL, "gateway-crds-url", defaults.Cilium.GatewayCRDsURL, "Gateway API 标准 CRD 清单，对应 cilium.gateway_crds_url")
	}
	bindCommand(cmd, func() (int, error) {
		feature := ""
		switch {
		case action == "install" && f.NArg() == 0:
		case action == "enable" && f.NArg() == 1 && f.Arg(0) == "ingress":
			feature = "ingressController.enabled"
		case action == "enable" && f.NArg() == 1 && f.Arg(0) == "gateway":
			feature = "gatewayAPI.enabled"
		default:
			return 2, errors.New("用法: opskit cilium install 或 opskit cilium enable ingress|gateway")
		}
		c, err := commandConfig(f, *config)
		if err != nil {
			return 2, err
		}
		setConfigFlag(f, "version", c.Cilium.Version)
		setConfigFlag(f, "chart-repo", c.Cilium.ChartRepo)
		setConfigFlag(f, "api-host", c.Cilium.APIHost)
		setConfigFlag(f, "api-port", c.Cilium.APIPort)
		if c.Cilium.Values != "" {
			configValues := c.Cilium.Values
			if !filepath.IsAbs(configValues) {
				configValues = filepath.Join(filepath.Dir(*config), configValues)
			}
			setConfigFlag(f, "values", configValues)
		}
		setConfigFlag(f, "gateway-crds-url", c.Cilium.GatewayCRDsURL)
		if *wait <= 0 || !ciliumChartVersion.MatchString(*version) {
			return 2, errors.New("需要正数 timeout 和 Cilium 1.20.x 完整 Chart 版本")
		}
		if err := validateKubeadmBase(*repo); err != nil {
			return 2, fmt.Errorf("--chart-repo: %w", err)
		}
		helmArgs := []string{"--namespace", "kube-system"}
		kubeArgs := []string{}
		if *kubeconfig != "" {
			kubeArgs = append(kubeArgs, "--kubeconfig", *kubeconfig)
			helmArgs = append(helmArgs, "--kubeconfig", *kubeconfig)
		}
		chartArgs := []string{"cilium", "cilium", "--repo", *repo, "--version", *version, "--wait", "--timeout", wait.String()}
		if action == "install" {
			port, err := strconv.Atoi(apiPort)
			if !ciliumAPIHost.MatchString(apiHost) || err != nil || port < 1 || port > 65535 {
				return 2, errors.New("须指定有效的 --api-host 和 --api-port")
			}
			if values != "" {
				chartArgs = append(chartArgs, "--values", values)
			}
			chartArgs = append(chartArgs, "--set-string", "k8sServiceHost="+apiHost, "--set", "k8sServicePort="+apiPort+
				",kubeProxyReplacement=true,ipam.mode=kubernetes,hubble.relay.enabled=true,hubble.ui.enabled=true,l7Proxy=true,ingressController.enabled=true,ingressController.loadbalancerMode=shared,ingressController.service.type=NodePort,gatewayAPI.enabled=false")
		} else {
			chartArgs = append(chartArgs, "--reuse-values", "--set", feature+"=true,rollOutCiliumPods=true,operator.rollOutPods=true")
		}
		if feature == "gatewayAPI.enabled" {
			if err := validateKubeadmBase(gatewayURL); err != nil {
				return 2, fmt.Errorf("--gateway-crds-url: %w", err)
			}
			fmt.Fprintln(out, "Gateway API CRD:", gatewayURL)
		}
		fmt.Fprintf(out, "Cilium %s: %s\nHelm 参数: %s\n", *version, action, strings.Join(chartArgs, " "))
		if *dryRun {
			if *kubeconfig != "" {
				fmt.Fprintln(out, "kubeconfig:", *kubeconfig)
			}
			if *clusterContext != "" {
				fmt.Fprintln(out, "目标 Kubernetes context:", *clusterContext)
			}
			return 0, nil
		}
		if _, err := exec.LookPath("helm"); err != nil {
			return 3, errors.New("未找到 Helm；请先执行 opskit helm install")
		}
		ctx, cancel := context.WithTimeout(parent, *wait)
		defer cancel()
		selected := *clusterContext
		if selected == "" {
			raw, err := commandOutput(ctx, nil, "kubectl", append(kubeArgs, "config", "current-context")...)
			if err != nil {
				return taskError(ctx, err)
			}
			selected = strings.TrimSpace(string(raw))
			if selected == "" {
				return 2, errors.New("未设置 Kubernetes context；请指定 --context")
			}
		}
		fmt.Fprintln(out, "目标 Kubernetes context:", selected)
		kubeArgs = append(kubeArgs, "--context", selected)
		helmArgs = append(helmArgs, "--kube-context", selected)
		kube := func(args ...string) ([]byte, error) {
			return commandOutput(ctx, nil, "kubectl", append(append([]string{}, kubeArgs...), args...)...)
		}
		runKube := func(input []byte, args ...string) error {
			return commandRun(ctx, input, out, diag, "kubectl", append(append([]string{}, kubeArgs...), args...)...)
		}
		runHelm := func(subcommand string, args ...string) error {
			return commandRun(ctx, nil, out, diag, "helm", append(append([]string{subcommand}, helmArgs...), args...)...)
		}
		if err := checkCiliumKubernetes(kube); err != nil {
			return taskError(ctx, err)
		}
		if action == "install" {
			if err := checkCiliumFirstInstall(kube); err != nil {
				return taskError(ctx, err)
			}
			if err := runHelm("install", chartArgs...); err != nil {
				return taskError(ctx, err)
			}
			if err := runKube(nil, "wait", "--for=condition=Ready", "nodes", "--all", "--timeout="+wait.String()); err != nil {
				return taskError(ctx, err)
			}
			if err := runKube(nil, "-n", "kube-system", "rollout", "status", "deployment/coredns", "--timeout="+wait.String()); err != nil {
				return taskError(ctx, err)
			}
			return 0, nil
		}
		if err := checkCiliumRelease(ctx, helmArgs, *version); err != nil {
			return taskError(ctx, err)
		}
		if feature == "gatewayAPI.enabled" {
			downloads := c.Install.DownloadDir
			if downloads == "" {
				downloads, err = defaultDownloadDir()
				if err != nil {
					return taskError(ctx, err)
				}
			}
			var manifest bytes.Buffer
			if err := downloadRetained(ctx, gatewayURL, &manifest, downloads, "gateway-api", *version); err != nil {
				return taskError(ctx, err)
			}
			if err := runKube(manifest.Bytes(), "apply", "--server-side", "-f", "-"); err != nil {
				return taskError(ctx, err)
			}
			names, err := gatewayCRDNames(manifest.Bytes())
			if err != nil {
				return taskError(ctx, err)
			}
			waitArgs := []string{"wait", "--for=condition=Established", "--timeout=" + wait.String()}
			for _, name := range names {
				waitArgs = append(waitArgs, "crd/"+name)
			}
			if err := runKube(nil, waitArgs...); err != nil {
				return taskError(ctx, err)
			}
		}
		if err := runHelm("upgrade", chartArgs...); err != nil {
			return taskError(ctx, err)
		}
		return 0, nil
	})
	return cmd, nil
}

func gatewayCRDNames(manifest []byte) ([]string, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(manifest))
	var names []string
	for {
		var doc struct {
			Kind     string `yaml:"kind"`
			Metadata struct {
				Name string `yaml:"name"`
			} `yaml:"metadata"`
		}
		err := decoder.Decode(&doc)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if doc.Kind == "CustomResourceDefinition" && doc.Metadata.Name != "" {
			names = append(names, doc.Metadata.Name)
		}
	}
	if len(names) == 0 {
		return nil, errors.New("Gateway API 清单未包含 CustomResourceDefinition")
	}
	return names, nil
}

func checkCiliumKubernetes(kube func(...string) ([]byte, error)) error {
	raw, err := kube("version", "-o", "json")
	if err != nil {
		return err
	}
	var version struct {
		ServerVersion struct {
			GitVersion string `json:"gitVersion"`
		} `json:"serverVersion"`
	}
	if err := json.Unmarshal(raw, &version); err != nil {
		return err
	}
	if !ciliumServerVersion.MatchString(version.ServerVersion.GitVersion) {
		return fmt.Errorf("Cilium 1.20.x 入口要求 Kubernetes 1.33～1.36，实际为 %q", version.ServerVersion.GitVersion)
	}
	return nil
}

func checkCiliumFirstInstall(kube func(...string) ([]byte, error)) error {
	raw, err := kube("get", "daemonsets", "--all-namespaces", "-o", "json")
	if err != nil {
		return err
	}
	var workloads struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
			Spec struct {
				Template struct {
					Spec struct {
						Containers []struct {
							Image string `json:"image"`
						} `json:"containers"`
					} `json:"spec"`
				} `json:"template"`
			} `json:"spec"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &workloads); err != nil {
		return err
	}
	for _, ds := range workloads.Items {
		names := []string{ds.Metadata.Name}
		for _, container := range ds.Spec.Template.Spec.Containers {
			names = append(names, container.Image)
		}
		for _, marker := range []string{"kube-proxy", "kindnet", "calico", "flannel", "cilium", "weave", "kube-router", "antrea", "canal", "aws-node"} {
			if strings.Contains(strings.ToLower(strings.Join(names, " ")), marker) {
				return fmt.Errorf("检测到 DaemonSet %s，此入口只支持首次安装且要求关闭 kube-proxy", ds.Metadata.Name)
			}
		}
	}
	return nil
}

func checkCiliumRelease(ctx context.Context, helmArgs []string, version string) error {
	args := append([]string{"list", "--filter", "^cilium$", "-o", "json"}, helmArgs...)
	raw, err := commandOutput(ctx, nil, "helm", args...)
	if err != nil {
		return err
	}
	var releases []struct {
		Chart  string `json:"chart"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &releases); err != nil {
		return err
	}
	if len(releases) != 1 || releases[0].Status != "deployed" || releases[0].Chart != "cilium-"+version {
		return fmt.Errorf("需要已部署的 cilium-%s Helm Release；--version 必须与已安装版本一致", version)
	}
	raw, err = commandOutput(ctx, nil, "helm", append([]string{"get", "values", "cilium", "--all", "-o", "json"}, helmArgs...)...)
	if err != nil {
		return err
	}
	var values struct {
		KubeProxyReplacement bool `json:"kubeProxyReplacement"`
		L7Proxy              bool `json:"l7Proxy"`
	}
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	if !values.KubeProxyReplacement || !values.L7Proxy {
		return errors.New("现有 Cilium 必须已启用 kubeProxyReplacement 和 l7Proxy")
	}
	return nil
}
