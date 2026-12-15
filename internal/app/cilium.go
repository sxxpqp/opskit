package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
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
var ciliumHostLabel = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
var ciliumServerVersion = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)([+-].*)?$`)

func ciliumServerVersionOK(version string) bool {
	match := ciliumServerVersion.FindStringSubmatch(version)
	if match == nil {
		return false
	}
	major, err := strconv.Atoi(match[1])
	if err != nil {
		return false
	}
	minor, err := strconv.Atoi(match[2])
	if err != nil {
		return false
	}
	return major > 1 || (major == 1 && minor >= 24)
}

func validCiliumAPIHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == ""
	}
	host = strings.TrimSuffix(host, ".")
	if len(host) > 253 || strings.Trim(host, "0123456789.") == "" {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if !ciliumHostLabel.MatchString(label) {
			return false
		}
	}
	return true
}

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
		f.StringVar(&values, "values", "", "本地 Helm values 文件，CLI 路径相对当前目录，cilium.values 相对 YAML 文件")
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
		setConfigFlag(f, "values", c.Cilium.Values)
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
			port, err := strconv.ParseUint(apiPort, 10, 16)
			if !validCiliumAPIHost(apiHost) || err != nil || port == 0 {
				return 2, errors.New("--api-host 只填写主机名或 IP，端口通过 --api-port 指定（1～65535）")
			}
			if values != "" {
				info, err := os.Stat(values)
				if err != nil || !info.Mode().IsRegular() {
					return 2, errors.New("--values / cilium.values 必须指向存在的本地普通文件")
				}
				chartArgs = append(chartArgs, "--values", values)
			}
			chartArgs = append(chartArgs, "--set-string", "k8sServiceHost="+apiHost, "--set", "k8sServicePort="+strconv.FormatUint(port, 10)+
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
		serverVersion, err := kubernetesServerVersion(kube)
		if err != nil {
			return taskError(ctx, err)
		}
		if feature == "gatewayAPI.enabled" && !kubernetesMinorAtLeast(serverVersion, 26) {
			chartArgs = append(chartArgs, "--set", "gatewayAPI.gatewayClass.create=false")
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
			crdManifest, extraDocs, err := splitGatewayManifest(manifest.Bytes())
			if err != nil {
				return taskError(ctx, err)
			}
			if err := runKube(crdManifest, "apply", "--server-side", "-f", "-"); err != nil {
				return taskError(ctx, err)
			}
			names, err := gatewayCRDNames(crdManifest)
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
			for _, doc := range extraDocs {
				args := append(append([]string{}, kubeArgs...), "apply", "--server-side", "-f", "-")
				raw, err := commandOutput(ctx, doc.body, "kubectl", args...)
				if err != nil {
					if strings.Contains(err.Error(), "no matches for kind") {
						fmt.Fprintf(out, "跳过 %s：目标集群未提供该资源类型\n", doc.kind)
						continue
					}
					return taskError(ctx, err)
				}
				if text := strings.TrimSpace(string(raw)); text != "" {
					fmt.Fprintln(out, text)
				}
			}
		}
		if err := runHelm("upgrade", chartArgs...); err != nil {
			return taskError(ctx, err)
		}
		if feature == "gatewayAPI.enabled" && !kubernetesMinorAtLeast(serverVersion, 26) {
			if err := ensureCiliumGatewayClass(kube, func(input []byte) error {
				return runKube(input, "apply", "--server-side", "-f", "-")
			}, out); err != nil {
				return taskError(ctx, err)
			}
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

type gatewayManifestDoc struct {
	kind string
	body []byte
}

func splitGatewayManifest(manifest []byte) ([]byte, []gatewayManifestDoc, error) {
	var crds bytes.Buffer
	var others []gatewayManifestDoc
	for _, doc := range splitYAMLDocuments(manifest) {
		var meta struct {
			Kind string `yaml:"kind"`
		}
		if err := yaml.Unmarshal(doc, &meta); err != nil {
			return nil, nil, err
		}
		if meta.Kind == "" {
			continue
		}
		if meta.Kind == "CustomResourceDefinition" {
			crds.WriteString("---\n")
			crds.Write(doc)
			if !bytes.HasSuffix(doc, []byte("\n")) {
				crds.WriteString("\n")
			}
			continue
		}
		others = append(others, gatewayManifestDoc{kind: meta.Kind, body: doc})
	}
	if crds.Len() == 0 {
		return nil, nil, errors.New("Gateway API 清单未包含 CustomResourceDefinition")
	}
	return crds.Bytes(), others, nil
}

func splitYAMLDocuments(manifest []byte) [][]byte {
	var docs [][]byte
	var current bytes.Buffer
	flush := func() {
		if len(bytes.TrimSpace(current.Bytes())) > 0 {
			docs = append(docs, current.Bytes())
		}
		current = bytes.Buffer{}
	}
	for _, line := range strings.Split(string(manifest), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "---") {
			flush()
			continue
		}
		current.WriteString(line)
		current.WriteString("\n")
	}
	flush()
	return docs
}

func kubernetesMinorAtLeast(version string, minor int) bool {
	match := ciliumServerVersion.FindStringSubmatch(version)
	if match == nil {
		return false
	}
	major, err := strconv.Atoi(match[1])
	if err != nil {
		return false
	}
	m, err := strconv.Atoi(match[2])
	if err != nil {
		return false
	}
	return major > 1 || (major == 1 && m >= minor)
}

func ensureCiliumGatewayClass(kube func(...string) ([]byte, error), apply func([]byte) error, out io.Writer) error {
	_, err := kube("get", "gatewayclass", "cilium", "-o", "name")
	if err == nil {
		return nil
	}
	if !strings.Contains(err.Error(), "NotFound") {
		return err
	}
	fmt.Fprintln(out, "创建 GatewayClass cilium（chart 在 Kubernetes 1.26 以下不渲染 GatewayClass）")
	return apply([]byte(`apiVersion: gateway.networking.k8s.io/v1
kind: GatewayClass
metadata:
  name: cilium
spec:
  controllerName: io.cilium/gateway-controller
  description: The default Cilium GatewayClass
`))
}

func kubernetesServerVersion(kube func(...string) ([]byte, error)) (string, error) {
	raw, err := kube("version", "-o", "json")
	if err != nil {
		return "", err
	}
	var version struct {
		ServerVersion struct {
			GitVersion string `json:"gitVersion"`
		} `json:"serverVersion"`
	}
	if err := json.Unmarshal(raw, &version); err != nil {
		return "", err
	}
	if !ciliumServerVersionOK(version.ServerVersion.GitVersion) {
		return version.ServerVersion.GitVersion, fmt.Errorf("Cilium 1.20.x 要求 Kubernetes 1.24 及以上，实际为 %q", version.ServerVersion.GitVersion)
	}
	return version.ServerVersion.GitVersion, nil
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
		identity := strings.ToLower(strings.Join(names, " "))
		for _, marker := range []string{"kube-proxy", "kindnet", "calico", "flannel", "cilium", "weave", "kube-router", "antrea", "canal", "aws-node"} {
			if strings.Contains(identity, marker) {
				return fmt.Errorf("检测到 DaemonSet %s，此入口只支持首次安装且要求关闭 kube-proxy", ds.Metadata.Name)
			}
		}
	}
	// Kubernetes IPAM needs a Pod CIDR on every node, even before it is Ready.
	raw, err = kube("get", "nodes", "-o", "json")
	if err != nil {
		return fmt.Errorf("读取节点 Pod CIDR: %w", err)
	}
	return checkCiliumPodCIDRs(raw)
}

func checkCiliumPodCIDRs(raw []byte) error {
	var nodes struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
			Spec struct {
				PodCIDR  string   `json:"podCIDR"`
				PodCIDRs []string `json:"podCIDRs"`
			} `json:"spec"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &nodes); err != nil {
		return fmt.Errorf("解析节点 Pod CIDR: %w", err)
	}
	if len(nodes.Items) == 0 {
		return errors.New("未找到节点，请等待节点注册并分配 Pod CIDR 后重试")
	}
	for _, node := range nodes.Items {
		cidrs := node.Spec.PodCIDRs
		if len(cidrs) == 0 {
			cidrs = []string{node.Spec.PodCIDR}
		}
		for _, cidr := range cidrs {
			if _, err := netip.ParsePrefix(cidr); err != nil {
				return fmt.Errorf("节点 %s 缺少有效的 Pod CIDR，请检查 spec.podCIDR / spec.podCIDRs 后重试", node.Metadata.Name)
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
