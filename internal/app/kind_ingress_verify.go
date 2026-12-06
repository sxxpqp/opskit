package app

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const kindIngressProbeBackend = "ingress-smoke-backend"

const kindIngressProbeManifest = `apiVersion: v1
kind: Pod
metadata:
  name: ingress-smoke-backend
  labels:
    app: ingress-smoke
spec:
  containers:
    - name: http
      image: registry.k8s.io/e2e-test-images/agnhost:2.39
      command: ["/agnhost"]
      args: ["netexec", "--http-port=8080"]
      readinessProbe:
        tcpSocket:
          port: 8080
---
apiVersion: v1
kind: Service
metadata:
  name: ingress-smoke
spec:
  selector:
    app: ingress-smoke
  ports:
    - port: 8080
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: ingress-smoke
spec:
  ingressClassName: nginx
  rules:
    - host: %s
      http:
        paths:
          - path: /hostname
            pathType: Exact
            backend:
              service:
                name: ingress-smoke
                port:
                  number: 8080
`

func verifyKindIngress(ctx context.Context, kubectl string, o clusterOptions, out, diag io.Writer) (err error) {
	namespace := "opskit-ingress-" + strings.ToLower(rand.Text())
	host := namespace + ".test"
	if err := commandRun(ctx, nil, out, diag, kubectl, o.kubeArgs("create", "namespace", namespace)...); err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		if cleanupErr := commandRun(cleanup, nil, out, diag, kubectl, o.kubeArgs("delete", "namespace", namespace, "--ignore-not-found", "--wait=false")...); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("清理 Ingress 验证命名空间 %s: %w", namespace, cleanupErr))
		}
	}()
	manifest := []byte(fmt.Sprintf(kindIngressProbeManifest, host))
	if err := commandRun(ctx, manifest, out, diag, kubectl, o.kubeArgs("-n", namespace, "apply", "-f", "-")...); err != nil {
		return err
	}
	if err := commandRun(ctx, nil, out, diag, kubectl, o.kubeArgs("-n", namespace, "wait", "--for=condition=Ready", "pod/"+kindIngressProbeBackend, "--timeout=120s")...); err != nil {
		return err
	}

	// Only this loopback probe accepts the default self-signed Kind certificate.
	transport := &http.Transport{TLSClientConfig: &tls.Config{ServerName: host, InsecureSkipVerify: true}}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   3 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	probeCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for _, route := range []struct {
		scheme string
		port   int
	}{{"http", o.httpPort}, {"https", o.httpsPort}} {
		endpoint := route.scheme + "://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(route.port)) + "/hostname"
		if err := waitKindIngressRoute(probeCtx, client, endpoint, host); err != nil {
			return fmt.Errorf("%s 路由 %s: %w", strings.ToUpper(route.scheme), endpoint, err)
		}
	}
	fmt.Fprintf(out, "Ingress HTTP/HTTPS 验证通过（宿主机端口 %d/%d）。\n", o.httpPort, o.httpsPort)
	return nil
}

func waitKindIngressRoute(ctx context.Context, client *http.Client, endpoint, host string) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return err
		}
		req.Host = host
		resp, err := client.Do(req)
		if err == nil {
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1024))
			resp.Body.Close()
			switch {
			case readErr != nil:
				err = readErr
			case resp.StatusCode == http.StatusOK && strings.TrimSpace(string(body)) == kindIngressProbeBackend:
				return nil
			default:
				err = fmt.Errorf("预期 HTTP 200 并返回测试后端名称，实际状态 %d，响应 %q", resp.StatusCode, body)
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w，最后一次请求: %v", ctx.Err(), err)
		case <-ticker.C:
		}
	}
}
