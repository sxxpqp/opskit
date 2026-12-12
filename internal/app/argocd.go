package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

var argoCDKubernetesVersion = regexp.MustCompile(`^v1\.(28|29|30|31)\.[0-9]+([-+][0-9A-Za-z.+-]+)?$`)

func newArgoCDInstallCommand(parent context.Context, out io.Writer) (*cobra.Command, error) {
	defaults, err := defaultInstallSettings()
	if err != nil {
		return nil, err
	}
	cmd := &cobra.Command{Use: "install", Long: "在 Kubernetes 1.28～1.31 安装 Argo CD v2.14.21 非 HA 清单，使用固定 argocd 命名空间。"}
	f := cmd.Flags()
	config := f.String("config", defaultConfigPath, "统一 YAML 配置")
	source := f.String("manifest-url", defaults.ArgoCD.ManifestURL, "清单下载地址；ARGOCD_MANIFEST_URL / install.argocd.manifest_url")
	manifest := f.String("manifest", "", "本地 v2.14.21 非 HA 清单；argocd.manifest")
	kubeconfig := f.String("kubeconfig", "", "kubeconfig 路径；默认遵循 kubectl")
	clusterContext := f.String("context", "", "目标 context；默认固定 current-context")
	dry := f.Bool("dry-run", false, "仅预览，不下载、不连接集群")
	timeout := f.Duration("timeout", 15*time.Minute, "下载、安装和就绪等待的总超时")
	bindCommand(cmd, func() (int, error) {
		if f.NArg() != 0 || *timeout <= 0 {
			return 2, errors.New("多余参数或 timeout 无效")
		}
		c, err := commandConfig(f, *config)
		if err != nil {
			return 2, err
		}
		setConfigFlag(f, "manifest", c.ArgoCD.Manifest)
		setEnvFlag(f, "manifest-url", "ARGOCD_MANIFEST_URL")
		setConfigFlag(f, "manifest-url", c.Install.ArgoCD.ManifestURL)
		fmt.Fprintln(out, "Argo CD v2.14.21 非 HA；namespace=argocd")
		if *manifest != "" {
			info, err := os.Stat(*manifest)
			if err != nil {
				return 2, err
			}
			if !info.Mode().IsRegular() || info.Size() == 0 {
				return 2, errors.New("本地 Argo CD 清单必须是非空普通文件")
			}
			fmt.Fprintln(out, "本地清单:", *manifest)
		} else {
			if err := validateKubeadmBase(*source); err != nil {
				return 2, fmt.Errorf("install.argocd.manifest_url: %w", err)
			}
			fmt.Fprintln(out, "清单下载地址:", *source)
		}
		if *dry {
			return 0, nil
		}

		ctx, cancel := context.WithTimeout(parent, *timeout)
		defer cancel()
		kube, err := selectedKubectl(ctx, *kubeconfig, *clusterContext, out)
		if err != nil {
			return taskError(ctx, err)
		}
		if err := checkArgoCDServerVersion(kube); err != nil {
			return taskError(ctx, err)
		}
		path := *manifest
		if path == "" {
			cache := c.Install.DownloadDir
			if cache == "" {
				cache, err = defaultDownloadDir()
				if err != nil {
					return 1, err
				}
			}
			file, err := os.CreateTemp("", "opskit-argocd-*.yaml")
			if err != nil {
				return 1, err
			}
			path = file.Name()
			defer os.Remove(path)
			err = downloadRetained(ctx, *source, file, cache, "argocd", "v2.14.21")
			if closeErr := file.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				return taskError(ctx, err)
			}
		}
		if err := applyArgoCD(ctx, kube, path, out); err != nil {
			return taskError(ctx, err)
		}
		fmt.Fprintln(out, "Argo CD 组件已就绪。使用同一 kubeconfig 和 context 转发 svc/argocd-server 的 443 端口。")
		return 0, nil
	})
	return cmd, nil
}

func checkArgoCDServerVersion(kube func(...string) ([]byte, error)) error {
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
		return fmt.Errorf("读取 Kubernetes API Server 版本: %w", err)
	}
	if !argoCDKubernetesVersion.MatchString(version.ServerVersion.GitVersion) {
		return fmt.Errorf("Argo CD v2.14.21 安装要求 Kubernetes 1.28～1.31，API Server 返回 %q", version.ServerVersion.GitVersion)
	}
	return nil
}

func applyArgoCD(ctx context.Context, kube func(...string) ([]byte, error), path string, out io.Writer) error {
	namespace, err := kube("get", "namespace", "argocd", "--ignore-not-found", "-o", "name")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(namespace)) == "" {
		if _, err := kube("create", "namespace", "argocd"); err != nil {
			return err
		}
	}
	raw, err := kube("-n", "argocd", "apply", "--server-side", "-f", path)
	if err != nil {
		return err
	}
	fmt.Fprint(out, string(raw))
	deadline, _ := ctx.Deadline()
	raw, err = kube("wait", "--for=condition=Established", "crd/applications.argoproj.io", "crd/applicationsets.argoproj.io", "crd/appprojects.argoproj.io", "--request-timeout=0", "--timeout="+time.Until(deadline).String())
	if err != nil {
		return fmt.Errorf("等待 Argo CD CRD: %w", err)
	}
	fmt.Fprint(out, string(raw))
	for _, workload := range []string{
		"deployment/argocd-server",
		"deployment/argocd-repo-server",
		"deployment/argocd-redis",
		"deployment/argocd-dex-server",
		"deployment/argocd-applicationset-controller",
		"deployment/argocd-notifications-controller",
		"statefulset/argocd-application-controller",
	} {
		raw, err := kube("-n", "argocd", "rollout", "status", workload, "--request-timeout=0", "--timeout="+time.Until(deadline).String())
		if err != nil {
			return fmt.Errorf("等待 %s: %w", workload, err)
		}
		fmt.Fprint(out, string(raw))
	}
	return nil
}
