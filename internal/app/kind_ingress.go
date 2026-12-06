package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
)

const kindIngressNodePatch = `kind: InitConfiguration
nodeRegistration:
  kubeletExtraArgs:
    node-labels: "ingress-ready=true"
`

type kindIngressSettings struct {
	Enabled      *bool  `yaml:"enabled"`
	Verify       *bool  `yaml:"verify"`
	Version      string `yaml:"version"`
	DownloadBase string `yaml:"download_base"`
}

func kindIngressSource(kubernetes, version, base string) (string, error) {
	// Upstream tested versions for the pinned Kind provider manifests.
	var minMinor, maxMinor int
	switch version {
	case "v1.8.4":
		minMinor, maxMinor = 24, 27
	case "v1.9.6":
		minMinor, maxMinor = 25, 29
	default:
		return "", fmt.Errorf("Ingress NGINX %s 未验证兼容性，可选 --ingress-version v1.8.4 或 v1.9.6", version)
	}
	parts := strings.Split(kubernetes, ".")
	minor, _ := strconv.Atoi(parts[1]) // applyClusterConfig 已检查版本格式。
	if parts[0] != "v1" || minor < minMinor || minor > maxMinor {
		return "", fmt.Errorf("Ingress NGINX %s 适配 Kubernetes 1.%d～1.%d，当前为 %s；请选择配套版本或使用 --ingress=false", version, minMinor, maxMinor, kubernetes)
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("ingress-download-base 必须是无凭据、查询参数或片段的 HTTP(S) 根地址")
	}
	return strings.TrimRight(u.String(), "/") + "/kubernetes/ingress-nginx/controller-" + version + "/deploy/static/provider/kind/deploy.yaml", nil
}

func installKindIngress(ctx context.Context, kubectl string, o clusterOptions, manifest []byte, version string, out, diag io.Writer) error {
	if err := commandRun(ctx, manifest, out, diag, kubectl, o.kubeArgs("apply", "-f", "-")...); err != nil {
		return err
	}
	const deployment = "deployment/ingress-nginx-controller"
	const namespace = "ingress-nginx"
	actual, err := commandOutput(ctx, nil, kubectl, o.kubeArgs("-n", namespace, "get", deployment, "-o", `jsonpath={.spec.template.spec.containers[?(@.name=="controller")].image}`)...)
	if err != nil {
		return err
	}
	image, _, _ := strings.Cut(strings.TrimSpace(string(actual)), "@")
	if !strings.HasSuffix(image, "/ingress-nginx/controller:"+version) {
		return fmt.Errorf("Ingress NGINX 镜像版本不匹配，要求 %s，实际为 %q", version, string(actual))
	}
	if err = waitKindIngressController(ctx, kubectl, o, out, diag); err != nil {
		return err
	}
	fmt.Fprintf(out, "Ingress NGINX %s 已就绪。\n", version)
	return nil
}

func waitKindIngressController(ctx context.Context, kubectl string, o clusterOptions, out, diag io.Writer) error {
	const namespace = "ingress-nginx"
	if err := commandRun(ctx, nil, out, diag, kubectl, o.kubeArgs("-n", namespace, "wait", "--for=condition=Complete", "job/ingress-nginx-admission-patch", "--timeout=180s")...); err != nil {
		return err
	}
	return commandRun(ctx, nil, out, diag, kubectl, o.kubeArgs("-n", namespace, "rollout", "status", "deployment/ingress-nginx-controller", "--timeout=180s")...)
}
