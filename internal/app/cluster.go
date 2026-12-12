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
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/sxxpqp/opskit"
	"gopkg.in/yaml.v3"
)

func explicitFlag(f *pflag.FlagSet, name string) bool {
	found := false
	f.Visit(func(v *pflag.Flag) {
		if v.Name == name {
			found = true
		}
	})
	return found
}
func setConfigFlag(f *pflag.FlagSet, name, value string) {
	if value != "" && !explicitFlag(f, name) && f.Lookup(name) != nil {
		_ = f.Set(name, value)
	}
}
func setEnvFlag(f *pflag.FlagSet, name, env string) {
	if value := os.Getenv(env); value != "" && !explicitFlag(f, name) && f.Lookup(name) != nil {
		_ = f.Set(name, value)
	}
}
func commandConfig(f *pflag.FlagSet, path string) (fileConfig, error) {
	c, err := readFileConfig(path, explicitFlag(f, "config"))
	if err != nil {
		return c, err
	}
	if path == defaultConfigPath && !explicitFlag(f, "config") {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			path = "opskit.yaml"
		}
	}
	base, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return c, err
	}
	resolve := func(s string) string {
		if s != "" && !filepath.IsAbs(s) {
			return filepath.Join(base, s)
		}
		return s
	}
	c.Install.DownloadDir = resolve(c.Install.DownloadDir)
	c.OpenEBS.Manifest = resolve(c.OpenEBS.Manifest)
	c.ArgoCD.Manifest = resolve(c.ArgoCD.Manifest)
	c.Cilium.Values = resolve(c.Cilium.Values)
	c.Middleware.Directory = resolve(c.Middleware.Directory)
	for i := range c.Middleware.Hosts {
		c.Middleware.Hosts[i].PrivateKeyPath = resolve(c.Middleware.Hosts[i].PrivateKeyPath)
	}
	c.Kind.Kubeconfig = resolve(c.Kind.Kubeconfig)
	resolveClusterPaths(&c.K8s, base)
	c.projectComponents()
	if strings.ContainsAny(c.Kind.Binary, "/\\") {
		c.Kind.Binary = resolve(c.Kind.Binary)
	}
	return c, nil
}

// Commands are executed as argument arrays, never interpolated into a host shell.
func commandOutput(ctx context.Context, input []byte, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "KIND_EXPERIMENTAL_PROVIDER=docker")
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	var output, diag bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &diag
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(diag.String()))
	}
	return output.Bytes(), nil
}
func commandRun(ctx context.Context, input []byte, out, diag io.Writer, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "KIND_EXPERIMENTAL_PROVIDER=docker")
	cmd.Stdout = out
	cmd.Stderr = diag
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

var clusterNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)

type clusterOptions struct {
	name, kubeconfig, binary, nodeVersion string
	workers, port, httpPort, httpsPort    int
	hostIP                                string
	cni                                   string
}

func clusterFlags(f *pflag.FlagSet) *clusterOptions {
	home, _ := os.UserHomeDir()
	o := &clusterOptions{}
	f.StringVar(&o.name, "name", "kubesphere-341", "kind 集群名")
	f.StringVar(&o.kubeconfig, "kubeconfig", filepath.Join(home, ".kube", "kind-kubesphere-341.config"), "kubeconfig 文件")
	f.StringVar(&o.binary, "kind-bin", "kind", "kind 可执行文件")
	f.StringVar(&o.nodeVersion, "version", "v1.24.7", "创建节点的 Kubernetes 版本")
	f.IntVar(&o.workers, "workers", 2, "worker 数量")
	f.IntVar(&o.port, "console-port", 30880, "0.0.0.0 上的 KS 控制台映射端口")
	f.IntVar(&o.httpPort, "http-port", 80, "Ingress HTTP 宿主机端口，映射控制平面节点 80，监听 0.0.0.0")
	f.IntVar(&o.httpsPort, "https-port", 443, "Ingress HTTPS 宿主机端口，映射控制平面节点 443，监听 0.0.0.0")
	return o
}
func applyClusterConfig(f *pflag.FlagSet, o *clusterOptions, c fileConfig) error {
	setEnvFlag(f, "name", "OPSKIT_KIND_NAME")
	setEnvFlag(f, "kubeconfig", "KUBECONFIG")
	setEnvFlag(f, "kind-bin", "OPSKIT_KIND_BIN")
	setEnvFlag(f, "version", "OPSKIT_KUBERNETES_VERSION")
	setConfigFlag(f, "name", c.Kind.Name)
	setConfigFlag(f, "kubeconfig", c.Kind.Kubeconfig)
	setConfigFlag(f, "kind-bin", c.Kind.Binary)
	setConfigFlag(f, "version", c.Kind.Kubernetes.Version)
	if c.Kind.Workers != nil {
		setConfigFlag(f, "workers", strconv.Itoa(*c.Kind.Workers))
	}
	if c.Kind.ConsolePort != 0 {
		setConfigFlag(f, "console-port", strconv.Itoa(c.Kind.ConsolePort))
	}
	if c.Kind.HTTPPort != 0 {
		setConfigFlag(f, "http-port", strconv.Itoa(c.Kind.HTTPPort))
	}
	if c.Kind.HTTPSPort != 0 {
		setConfigFlag(f, "https-port", strconv.Itoa(c.Kind.HTTPSPort))
	}
	if !explicitFlag(f, "kubeconfig") {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		o.kubeconfig = filepath.Join(home, ".kube", "kind-"+o.name+".config")
	}
	o.binary = configuredKindBinary(c, o.binary)
	if !clusterNamePattern.MatchString(o.name) || o.workers < 0 || o.workers > 100 || o.port < 1 || o.port > 65535 {
		return errors.New("集群名、workers 或 console-port 无效")
	}
	if o.httpPort < 1 || o.httpPort > 65535 || o.httpsPort < 1 || o.httpsPort > 65535 || o.httpPort == o.httpsPort || o.httpPort == o.port || o.httpsPort == o.port {
		return errors.New("http-port、https-port 须在 1～65535，且不能互相或与 console-port 重复")
	}
	if !versionPattern.MatchString(o.nodeVersion) {
		return errors.New("Kubernetes 版本须为 vX.Y.Z")
	}
	return nil
}
func configuredKindBinary(c fileConfig, binary string) string {
	if binary != "kind" {
		return binary
	}
	home, err := os.UserHomeDir()
	if err != nil || !versionPattern.MatchString(c.Versions.Kind) {
		return binary
	}
	name := "kind"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(home, ".local", "share", "opskit", "kind", c.Versions.Kind, name)
	if _, err := os.Stat(path); err == nil {
		return path
	}
	return binary
}

func (o clusterOptions) kubeArgs(args ...string) []string {
	return append([]string{"--kubeconfig", o.kubeconfig, "--context", "kind-" + o.name, "--request-timeout=30s"}, args...)
}
func renderKind(o clusterOptions, installIngress bool) ([]byte, error) {
	ports := []any{
		map[string]any{"containerPort": 80, "hostPort": o.httpPort, "listenAddress": "0.0.0.0", "protocol": "TCP"},
		map[string]any{"containerPort": 443, "hostPort": o.httpsPort, "listenAddress": "0.0.0.0", "protocol": "TCP"},
		map[string]any{"containerPort": 30880, "hostPort": o.port, "listenAddress": "0.0.0.0", "protocol": "TCP"},
	}
	controlPlane := map[string]any{"role": "control-plane", "image": "kindest/node:" + o.nodeVersion, "extraPortMappings": ports}
	var patches []string
	if installIngress {
		patches = append(patches, kindIngressNodePatch)
	} else {
		controlPlane["labels"] = map[string]string{"ingress-ready": "true"}
	}
	nodes := []any{controlPlane}

	for i := 0; i < o.workers; i++ {
		nodes = append(nodes, map[string]any{"role": "worker", "image": "kindest/node:" + o.nodeVersion})
	}
	config := map[string]any{"kind": "Cluster", "apiVersion": "kind.x-k8s.io/v1alpha4", "nodes": nodes}
	networking := map[string]any{}
	if o.cni == "cilium" {
		networking["disableDefaultCNI"] = true
		networking["kubeProxyMode"] = "none"
		delete(controlPlane, "extraPortMappings")
	}
	if o.hostIP != "" {
		ip, err := netip.ParseAddr(o.hostIP)
		if err != nil || !ip.Is4() || (!ip.IsGlobalUnicast() && !ip.IsLoopback()) {
			return nil, errors.New("--host-ip / kind.host_ip 必须是宿主机 IPv4 单播地址")
		}
		networking["apiServerAddress"] = o.hostIP
		sans := []string{"127.0.0.1"}
		if o.hostIP != sans[0] {
			sans = append(sans, o.hostIP)
		}
		patch, err := yaml.Marshal(map[string]any{"kind": "ClusterConfiguration", "apiServer": map[string]any{"certSANs": sans}})
		if err != nil {
			return nil, err
		}
		patches = append(patches, string(patch))
	}
	if len(patches) != 0 {
		controlPlane["kubeadmConfigPatches"] = patches
	}
	if len(networking) != 0 {
		config["networking"] = networking
	}
	return yaml.Marshal(config)
}
func newKindCommand(parent context.Context, action string, out, diag io.Writer) (*cobra.Command, error) {
	cmd := &cobra.Command{Use: action}
	f := cmd.Flags()
	path := f.String("config", defaultConfigPath, "统一配置文件")
	o := clusterFlags(f)
	var dryRun, setup bool
	var ingressEnabled, ingressVerify bool
	var ingressVersion, ingressDownloadBase string
	if action == "delete" {
		f.BoolVar(&dryRun, "dry-run", false, "仅预览删除，不执行")
	}
	if action == "create" {
		cmd.Example = "  opskit kind create --setup --host-ip 192.168.1.20"
		f.BoolVar(&dryRun, "dry-run", false, "预览集群和 Ingress 配置，不下载、安装工具或创建集群")
		f.BoolVar(&setup, "setup", false, "安装缺失的 kind 和 kubectl，并配置节点 containerd 镜像源")
		f.StringVar(&o.cni, "cni", "kindnet", "节点网络 kindnet 或 cilium；对应 kind.cni")
		f.StringVar(&o.hostIP, "host-ip", "", "API Server 监听的宿主机 IPv4，并加入证书 SAN")
		var defaults fileConfig
		if err := yamlClusterDefaults(&defaults); err != nil {
			return nil, err
		}
		ingress := defaults.Kind.Ingress
		f.BoolVar(&ingressEnabled, "ingress", ingress.Enabled == nil || *ingress.Enabled, "创建后部署 Ingress NGINX，可用 --ingress=false 跳过，对应 kind.ingress.enabled")
		f.BoolVar(&ingressVerify, "ingress-verify", ingress.Verify != nil && *ingress.Verify, "部署 Ingress 后验证宿主机 HTTP/HTTPS 路由，对应 kind.ingress.verify")
		f.StringVar(&ingressVersion, "ingress-version", ingress.Version, "Ingress NGINX 完整版本，对应 kind.ingress.version")
		f.StringVar(&ingressDownloadBase, "ingress-download-base", ingress.DownloadBase, "Ingress 清单下载源根地址，对应 kind.ingress.download_base")
	}
	logDir := f.String("directory", "", "导出诊断日志的目录")
	timeout := f.Duration("timeout", 10*time.Minute, "任务超时")
	bindCommand(cmd, func() (int, error) {
		if f.NArg() != 0 || *timeout <= 0 {
			return 2, errors.New("多余参数或 timeout 无效")
		}
		c, err := commandConfig(f, *path)
		if err != nil {
			return 2, err
		}
		if err = applyClusterConfig(f, o, c); err != nil {
			return 2, err
		}
		ctx, cancel := context.WithTimeout(parent, *timeout)
		defer cancel()
		switch action {
		case "create":
			requestedIngress := explicitFlag(f, "ingress") && ingressEnabled || explicitFlag(f, "ingress-verify") && ingressVerify
			setConfigFlag(f, "cni", c.Kind.CNI)
			setConfigFlag(f, "host-ip", c.Kind.HostIP)
			if c.Kind.Ingress.Enabled != nil {
				setConfigFlag(f, "ingress", strconv.FormatBool(*c.Kind.Ingress.Enabled))
			}
			if c.Kind.Ingress.Verify != nil {
				setConfigFlag(f, "ingress-verify", strconv.FormatBool(*c.Kind.Ingress.Verify))
			}
			setConfigFlag(f, "ingress-version", c.Kind.Ingress.Version)
			setConfigFlag(f, "ingress-download-base", c.Kind.Ingress.DownloadBase)
			switch o.cni {
			case "cilium":
				if requestedIngress {
					return 2, errors.New("Cilium 模式请在安装 CNI 后使用 opskit cilium enable 配置入口")
				}
				if !ciliumServerVersion.MatchString(o.nodeVersion) {
					return 2, errors.New("Cilium 模式要求 Kubernetes 1.33～1.36，请指定兼容的 --version")
				}
				ingressEnabled = false
			case "kindnet":
			default:
				return 2, errors.New("--cni 须为 kindnet 或 cilium")
			}
			var ingressSource string
			if ingressEnabled {
				ingressSource, err = kindIngressSource(o.nodeVersion, ingressVersion, ingressDownloadBase)
				if err != nil {
					return 2, err
				}
			}
			config, err := renderKind(*o, ingressEnabled)
			if err != nil {
				return 1, err
			}
			fmt.Fprintf(out, "kind create: %s; Kubernetes %s; workers=%d; kubeconfig=%s\n", o.name, o.nodeVersion, o.workers, o.kubeconfig)
			if o.cni == "cilium" {
				fmt.Fprintln(out, "Cilium 模式：关闭默认 CNI 和 kube-proxy，入口在安装 Cilium 后配置。")
			} else {
				fmt.Fprintf(out, "Ingress 端口: 0.0.0.0:%d → control-plane:80，0.0.0.0:%d → control-plane:443\n", o.httpPort, o.httpsPort)
			}
			if ingressEnabled {
				fmt.Fprintf(out, "Ingress NGINX %s 清单: %s\n", ingressVersion, ingressSource)
				if ingressVerify {
					fmt.Fprintln(out, "Ingress HTTP/HTTPS 自动验证已开启。")
				} else {
					fmt.Fprintln(out, "Ingress HTTP/HTTPS 自动验证已关闭。")
				}
			}
			if o.cni != "cilium" {
				fmt.Fprintf(out, "KS 控制台端口: 0.0.0.0:%d → control-plane:30880\n", o.port)
			}
			if dryRun {
				if _, err = out.Write(config); err != nil {
					return 1, err
				}
				if setup {
					fmt.Fprintln(out, "实际执行时将安装缺失的 kind 和 kubectl，并配置节点 containerd 镜像源。")
				}
				fmt.Fprintln(out, "仅预览：未创建集群；去掉 --dry-run 执行创建。")
				return 0, nil
			}
			kubectl := "kubectl"
			if setup {
				if _, err = commandOutput(ctx, nil, "docker", "info"); err != nil {
					return 3, fmt.Errorf("Docker 不可用；请启动 Docker 并确认当前用户可运行 docker info：%w", err)
				}
				var defaults fileConfig
				if err = yaml.Unmarshal(opskit.ConfigTemplate, &defaults); err != nil {
					return 1, err
				}
				if c.Mirrors.Containerd == nil {
					c.Mirrors.Containerd = defaults.Mirrors.Containerd
				}
				if _, err = renderHosts(c.Mirrors.Containerd); err != nil {
					return 2, err
				}
				version := c.Kind.Version
				if version == "" {
					version = defaults.Kind.Version
				}
				kubectl, err = setupKindTools(ctx, f, *path, o, version, out, diag)
				if err != nil {
					return 3, err
				}
			}
			if _, err = exec.LookPath(kubectl); err != nil {
				return 3, fmt.Errorf("未找到 kubectl；请先执行 %s：%w", kindKubectlInstallHint(o.nodeVersion), err)
			}
			if _, err = exec.LookPath("docker"); err != nil {
				return 3, fmt.Errorf("未找到 Docker；%s：%w", kindDockerInstallHint(runtime.GOOS), err)
			}
			if _, err = exec.LookPath(o.binary); err != nil {
				return 3, fmt.Errorf("kind 命令 %s 不可用；请执行 opskit kind install 或用 --kind-bin 指定可执行文件：%w", o.binary, err)
			}
			if !setup {
				if _, err = commandOutput(ctx, nil, "docker", "info"); err != nil {
					return 3, fmt.Errorf("Docker 不可用；请启动 Docker 并确认当前用户可运行 docker info：%w", err)
				}
			}
			if c.Versions.Kind != "" {
				if err = verifyKind(ctx, o.binary, c.Versions.Kind); err != nil {
					return 3, err
				}
			}
			current, err := commandOutput(ctx, nil, o.binary, "get", "clusters")
			if err != nil {
				return 3, err
			}
			for _, name := range strings.Fields(string(current)) {
				if name == o.name {
					return 1, fmt.Errorf("集群 %s 已存在，保留现有拓扑；请使用 kind status", name)
				}
			}
			var manifest bytes.Buffer
			if ingressEnabled {
				if err = download(ctx, ingressSource, &manifest); err != nil {
					return 1, fmt.Errorf("下载 Ingress NGINX %s 清单: %w", ingressVersion, err)
				}
				if len(bytes.TrimSpace(manifest.Bytes())) == 0 {
					return 1, fmt.Errorf("Ingress NGINX %s 清单为空: %s", ingressVersion, ingressSource)
				}
			}
			if err = os.MkdirAll(filepath.Dir(o.kubeconfig), 0700); err != nil {
				return 1, err
			}
			wait := "180s"
			if o.cni == "cilium" {
				wait = "0s"
			}
			if err = commandRun(ctx, config, out, diag, o.binary, "create", "cluster", "--name", o.name, "--config", "-", "--kubeconfig", o.kubeconfig, "--retain", "--wait", wait); err != nil {
				return 1, err
			}
			if setup {
				if err = mirrorKindNodes(ctx, o.name, o.binary, c.Mirrors.Containerd, true, out, diag); err != nil {
					return 1, fmt.Errorf("集群已创建，配置镜像源失败，可用 opskit mirror containerd --kind %s 重试：%w", o.name, err)
				}
			}
			if o.cni == "cilium" {
				fmt.Fprintf(out, "安装 CNI: opskit cilium install --kubeconfig %q --api-host %s-control-plane\n", o.kubeconfig, o.name)
				return 0, nil
			}
			if err = commandRun(ctx, nil, out, diag, kubectl, o.kubeArgs("wait", "--for=condition=Ready", "nodes", "--all", "--timeout=180s")...); err != nil {
				return 1, err
			}
			if ingressEnabled {
				if err = installKindIngress(ctx, kubectl, *o, manifest.Bytes(), ingressVersion, out, diag); err != nil {
					return 1, fmt.Errorf("集群 %s 已创建，Ingress NGINX %s 安装失败: %w", o.name, ingressVersion, err)
				}
				if ingressVerify {
					if err = verifyKindIngress(ctx, kubectl, *o, out, diag); err != nil {
						return 1, fmt.Errorf("集群 %s 已创建，Ingress HTTP/HTTPS 验证失败: %w", o.name, err)
					}
				}
			}
			return 0, nil
		case "verify":
			kubectl, err := exec.LookPath("kubectl")
			if err != nil {
				return 3, fmt.Errorf("未找到 kubectl；请先执行 %s：%w", kindKubectlInstallHint(o.nodeVersion), err)
			}
			if err = waitKindIngressController(ctx, kubectl, *o, out, diag); err != nil {
				return 1, err
			}
			return 0, verifyKindIngress(ctx, kubectl, *o, out, diag)

		case "status":
			for _, a := range [][]string{{"get", "nodes", "-o", "wide"}, {"get", "pods", "-A"}, {"get", "sc"}, {"get", "pvc", "-A"}} {
				if err = commandRun(ctx, nil, out, diag, "kubectl", o.kubeArgs(a...)...); err != nil {
					return 1, err
				}
			}
		case "logs":
			if *logDir == "" {
				*logDir, err = os.MkdirTemp("", "opskit-kind-logs-")
				if err != nil {
					return 1, err
				}
			}
			err = commandRun(ctx, nil, out, diag, o.binary, "export", "logs", *logDir, "--name", o.name)
			if err == nil {
				fmt.Fprintln(out, "日志目录:", *logDir)
			}
		case "delete":
			if dryRun {
				fmt.Fprintf(out, "预览: 删除 kind 集群 %s；去掉 --dry-run 执行删除\n", o.name)
				return 0, nil
			}
			fmt.Fprintf(out, "删除 kind 集群: %s\n", o.name)
			err = commandRun(ctx, nil, out, diag, o.binary, "delete", "cluster", "--name", o.name, "--kubeconfig", o.kubeconfig)
		case "use", "unuse":
			err = switchKindContext(ctx, *o, action, out)
		}
		if err != nil {
			return 1, err
		}
		return 0, nil
	})
	return cmd, nil
}

func setupKindTools(ctx context.Context, f *pflag.FlagSet, configPath string, o *clusterOptions, kindVersion string, out, diag io.Writer) (string, error) {
	args := []string{}
	if explicitFlag(f, "config") {
		args = append(args, "--config", configPath)
	}
	kubectl := "kubectl"
	for _, tool := range []struct {
		path    *string
		name    string
		version string
		install func(context.Context, io.Writer, io.Writer) (*cobra.Command, error)
	}{
		{&o.binary, "kind", kindVersion, newKindInstallCommand},
		{&kubectl, "kubectl", o.nodeVersion, newKubectlInstallCommand},
	} {
		if _, err := exec.LookPath(*tool.path); err == nil {
			continue
		} else if *tool.path != tool.name {
			return "", fmt.Errorf("%s 命令 %s 不可用：%w", tool.name, *tool.path, err)
		}
		dir, err := defaultKindLinkDir()
		if err != nil {
			return "", err
		}
		cmd, err := tool.install(ctx, out, diag)
		if err != nil {
			return "", err
		}
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		cmd.SetArgs(append([]string{"--version", tool.version, "--link-dir", dir}, args...))
		if err = cmd.ExecuteContext(ctx); err != nil {
			return "", fmt.Errorf("安装 %s：%w", tool.name, err)
		}
		binary := tool.name
		if runtime.GOOS == "windows" {
			binary += ".exe"
		}
		*tool.path = filepath.Join(dir, binary)
	}
	return kubectl, nil
}

func switchKindContext(ctx context.Context, o clusterOptions, action string, out io.Writer) error {
	// Work in a separate merged file, so merge failure cannot truncate the user's kubeconfig.
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	target := os.Getenv("OPSKIT_USER_KUBECONFIG")
	if target == "" {
		target = filepath.Join(home, ".kube", "config")
	}
	state := o.kubeconfig + ".previous-context"
	if action == "unuse" {
		previous, err := os.ReadFile(state)
		if err != nil {
			return err
		}
		args := []string{"--kubeconfig", target, "config", "use-context", string(previous)}
		if len(previous) == 0 {
			args = []string{"--kubeconfig", target, "config", "unset", "current-context"}
		}
		if err := commandRun(ctx, nil, out, out, "kubectl", args...); err != nil {
			return err
		}
		return os.Remove(state)
	}
	if filepath.Clean(target) == filepath.Clean(o.kubeconfig) {
		return errors.New("用户 kubeconfig 与 kind kubeconfig 不能为同一文件")
	}
	var previous []byte
	if _, err = os.Stat(state); os.IsNotExist(err) {
		if _, e := os.Stat(target); e == nil {
			previous, err = commandOutput(ctx, nil, "kubectl", "--kubeconfig", target, "config", "view", "-o", "jsonpath={.current-context}")
			if err != nil {
				return err
			}
		}
		if err = writeConfigFile(state, previous, out); err != nil {
			return err
		}
	}
	cmd := exec.CommandContext(ctx, "kubectl", "config", "view", "--raw", "--flatten")
	cmd.Env = append(os.Environ(), "KUBECONFIG="+o.kubeconfig+string(os.PathListSeparator)+target)
	data, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("合并 kubeconfig: %w", err)
	}
	if err = writeConfigFile(target, data, out); err != nil {
		return err
	}
	return commandRun(ctx, nil, out, out, "kubectl", "--kubeconfig", target, "config", "use-context", "kind-"+o.name)
}

// Generic JSON node shape used for compatibility/readiness checks.
type clusterNodes struct {
	Items []struct {
		Metadata struct {
			Name string `json:"name"`
		} `json:"metadata"`
		Status struct {
			NodeInfo struct {
				KubeletVersion string `json:"kubeletVersion"`
			} `json:"nodeInfo"`
			Conditions []struct{ Type, Status string } `json:"conditions"`
		} `json:"status"`
	} `json:"items"`
}

func decodeNodes(data []byte) (clusterNodes, error) {
	var n clusterNodes
	err := json.Unmarshal(data, &n)
	return n, err
}
