package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// An existing cluster is never silently reconfigured. Only a node with no
// bootstrap attempt or an early single-control-plane endpoint correction may
// proceed; the caller checks actual disk/API state before making any changes.
func planClusterFingerprintRecovery(state clusterNodeState, c clusterSettings, plan clusterNodePlan, oldEndpoint string) (bool, error) {
	if state.Fingerprint == "" || state.Fingerprint == clusterFingerprint(c) {
		if state.RecoveryEndpoint != "" {
			return false, errors.New("恢复状态与部署指纹不一致")
		}
		return false, nil
	}
	if !state.Started && state.CAHash == "" && state.RecoveryEndpoint == "" {
		return false, nil
	}
	reject := errors.New("节点目标版本/网络与已有部署不一致，不隐式升级或更改集群")
	if !plan.Master || !state.Setup || !state.Started || state.CAHash != "" ||
		c.ControlPlaneEndpoint.Address != plan.Address || c.ControlPlaneEndpoint.Port != 6443 {
		return false, reject
	}
	host, port, err := net.SplitHostPort(oldEndpoint)
	if err != nil || validateKubeadmEndpoint(oldEndpoint) != nil {
		return false, reject
	}
	oldPort, err := strconv.Atoi(port)
	if err != nil {
		return false, reject
	}
	previous := c
	previous.ControlPlaneEndpoint.Address = host
	previous.ControlPlaneEndpoint.Port = oldPort
	if clusterFingerprint(previous) != state.Fingerprint {
		return false, reject
	}
	return true, nil
}

func clusterKubeconfigEndpoint(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var cfg struct {
		Clusters []struct {
			Cluster struct {
				Server string `yaml:"server"`
			} `yaml:"cluster"`
		} `yaml:"clusters"`
	}
	if err = yaml.Unmarshal(raw, &cfg); err != nil {
		return "", err
	}
	if len(cfg.Clusters) != 1 {
		return "", errors.New("kubeconfig 集群列表无效")
	}
	u, err := url.Parse(cfg.Clusters[0].Cluster.Server)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("kubeconfig API 地址无效")
	}
	if err = validateKubeadmEndpoint(u.Host); err != nil {
		return "", err
	}
	return u.Host, nil
}

func verifyClusterInitRecovery(ctx context.Context, c fileConfig, plan clusterNodePlan, state clusterNodeState, oldEndpoint string) error {
	const admin = "/etc/kubernetes/admin.conf"
	for _, name := range []string{"etcd", "kube-apiserver", "kube-controller-manager", "kube-scheduler"} {
		if info, err := os.Stat("/etc/kubernetes/manifests/" + name + ".yaml"); err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("缺少已生成的静态 Pod %s，不自动恢复", name)
		}
	}
	adminHash, err := kubeconfigCAHash(admin)
	if err != nil {
		return err
	}
	for _, name := range []string{"admin.conf", "kubelet.conf"} {
		path := "/etc/kubernetes/" + name
		hash, err := kubeconfigCAHash(path)
		if err != nil || hash != adminHash {
			return fmt.Errorf("%s CA 不一致或无法读取，不自动恢复", name)
		}
		endpoint, err := clusterKubeconfigEndpoint(path)
		if err != nil || (endpoint != oldEndpoint && endpoint != c.Kubeadm.ControlPlaneEndpoint) {
			return fmt.Errorf("%s API 地址不符合预期，不自动恢复", name)
		}
		if endpoint == c.Kubeadm.ControlPlaneEndpoint && state.RecoveryEndpoint == "" {
			return fmt.Errorf("%s 已指向新地址但无恢复记录，不自动接管", name)
		}
	}
	// kubeadm uses local endpoints for scheduler/controller-manager; do not
	// rewrite or restart these Pods if they have a nonstandard configuration.
	for _, name := range []string{"controller-manager.conf", "scheduler.conf"} {
		endpoint, err := clusterKubeconfigEndpoint("/etc/kubernetes/" + name)
		if err != nil || (endpoint != "127.0.0.1:6443" && endpoint != "localhost:6443" && endpoint != c.Kubeadm.ControlPlaneEndpoint) {
			return fmt.Errorf("%s 不是标准本地 API 地址，不自动恢复", name)
		}
	}
	kube := func(args ...string) ([]byte, error) {
		return commandOutput(ctx, nil, "kubectl", append([]string{"--kubeconfig", admin, "--server=https://" + c.Kubeadm.ControlPlaneEndpoint, "--request-timeout=10s"}, args...)...)
	}
	return verifyEarlyClusterAPI(kube, c.K8s, plan, state.RecoveryEndpoint != "")
}

// A successful authenticated TLS request is required; a timeout, unauthorized
// response or unknown object state is not proof of a fresh cluster.
func verifyEarlyClusterAPI(kube func(...string) ([]byte, error), c clusterSettings, plan clusterNodePlan, pending bool) error {
	raw, err := kube("get", "--raw=/readyz")
	if err != nil {
		return fmt.Errorf("新 Endpoint 未通过 TLS/API 就绪检查: %w", err)
	}
	if strings.TrimSpace(string(raw)) != "ok" {
		return errors.New("新 Endpoint 未就绪")
	}
	raw, err = kube("version", "--output=json")
	if err != nil {
		return err
	}
	if err = validateClusterServerVersion(raw, c.Kubernetes.Version); err != nil {
		return err
	}
	raw, err = kube("get", "configmap", "kubeadm-config", "-n", "kube-system", "--ignore-not-found", "-o", "json")
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(raw)) != 0 {
		if !pending {
			return errors.New("控制平面已上传 kubeadm-config，不自动迁移 Endpoint")
		}
		var cm struct {
			Data map[string]string `json:"data"`
		}
		var cfg struct {
			Endpoint string `yaml:"controlPlaneEndpoint"`
			Version string `yaml:"kubernetesVersion"`
			Networking struct {
				Pod string `yaml:"podSubnet"`
				Service string `yaml:"serviceSubnet"`
			} `yaml:"networking"`
		}
		if json.Unmarshal(raw, &cm) != nil || yaml.Unmarshal([]byte(cm.Data["ClusterConfiguration"]), &cfg) != nil ||
			cfg.Endpoint != net.JoinHostPort(c.ControlPlaneEndpoint.Address, strconv.Itoa(c.ControlPlaneEndpoint.Port)) ||
			cfg.Version != c.Kubernetes.Version || cfg.Networking.Pod != c.Network.PodSubnet || cfg.Networking.Service != c.Network.ServiceSubnet {
			return errors.New("已上传的 kubeadm-config 与恢复目标不一致")
		}
	}
	raw, err = kube("get", "nodes", "-o", "json")
	if err != nil {
		return err
	}
	var nodes struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
		} `json:"items"`
	}
	if err = json.Unmarshal(raw, &nodes); err != nil || nodes.Items == nil {
		return errors.New("无法确认实际节点列表，不自动恢复")
	}
	for _, node := range nodes.Items {
		if !pending || node.Metadata.Name != plan.Host {
			return errors.New("集群已有注册节点，不自动迁移 Endpoint")
		}
	}
	return nil
}

func resumeClusterInit(ctx context.Context, c fileConfig, plan clusterNodePlan, oldEndpoint, root string, out, diag io.Writer) error {
	// Preserve the existing CA, client keys, kubelet data, etcd and runtime.
	for _, name := range []string{"admin.conf", "kubelet.conf"} {
		path := "/etc/kubernetes/" + name
		endpoint, err := clusterKubeconfigEndpoint(path)
		if err != nil {
			return err
		}
		if endpoint == c.Kubeadm.ControlPlaneEndpoint {
			continue
		}
		if endpoint != oldEndpoint {
			return fmt.Errorf("%s 已发生其他变化，停止恢复", name)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		raw, err = rewriteClusterKubeconfig(raw, c.Kubeadm.ControlPlaneEndpoint)
		if err != nil {
			return err
		}
		if err = writeClusterNodeState(path, raw); err != nil {
			return err
		}
	}
	settings := c.Kubeadm
	settings.NodeName, settings.NodeIP, settings.AdvertiseAddress = plan.Host, plan.Address, plan.Address
	data, err := renderKubeadm("init", c.K8s.Kubernetes.Version, settings)
	if err != nil {
		return err
	}
	path := filepath.Join(root, "recovery-init.yaml")
	if err = bytesFile(path, data); err != nil {
		return err
	}
	defer os.Remove(path)
	if err = commandRun(ctx, nil, out, diag, "systemctl", "restart", "kubelet"); err != nil {
		return err
	}
	// The early phases already completed and the static Pods are healthy.
	// Run wait-control-plane and all remaining phases; do NOT skip upload
	// configuration, mark-control-plane, bootstrap-token or addons.
	if err = commandRun(ctx, nil, out, diag, "kubeadm", "init", "--config", path, "--skip-phases=preflight,certs,kubeconfig,etcd,control-plane,kubelet-start"); err != nil {
		return err
	}
	return commandRun(ctx, nil, out, diag, "kubectl", "--kubeconfig", "/etc/kubernetes/admin.conf", "apply", "-f", filepath.Join(root, "network.yaml"))
}

// A stale Started flag alone is not evidence of cluster ownership. Only
// reconcile a never-completed master after read-only checks prove that all
// bootstrap artifacts and runtime sandboxes/containers have been cleared.
func reconcileClearedMasterState(state *clusterNodeState, root string, verifyCRI func() error) (bool, error) {
	if !state.Started {
		return false, nil
	}
	if _, err := os.Lstat(filepath.Join(root, "etc/kubernetes/admin.conf")); err == nil {
		return false, nil
	} else if !os.IsNotExist(err) {
		return false, err
	}
	if !state.Setup || state.CAHash != "" || state.RecoveryEndpoint != "" {
		return false, errors.New("控制平面 admin.conf 缺失但已有初始化/恢复记录，不自动重建")
	}
	if err := kubeadmFreshNodeAt(root); err != nil {
		return false, err
	}
	for _, name := range []string{
		"etc/kubernetes/bootstrap-kubelet.conf", "etc/kubernetes/controller-manager.conf",
		"etc/kubernetes/scheduler.conf", "etc/kubernetes/super-admin.conf",
		"var/lib/kubelet/config.yaml", "var/lib/kubelet/kubeadm-flags.env",
		"var/lib/kubelet/instance-config.yaml",
	} {
		if err := ensureRuntimeAbsent(filepath.Join(root, name)); err != nil {
			return false, fmt.Errorf("控制平面仍有初始化配置，不自动重建: %w", err)
		}
	}
	for _, name := range []string{"etc/kubernetes/pki", "var/lib/etcd", "var/lib/kubelet/pki", "var/lib/kubelet/pods"} {
		if err := ensureAbsentOrEmptyDir(filepath.Join(root, name)); err != nil {
			return false, err
		}
	}
	if err := verifyCRI(); err != nil {
		return false, err
	}
	state.Started = false
	return true, nil
}

func verifyClearedMasterCRI(ctx context.Context, socket string) error {
	for _, args := range [][]string{{"ps", "-a", "-q"}, {"pods", "-q"}} {
		raw, err := commandOutput(ctx, nil, "crictl", append([]string{"--timeout=5s", "--runtime-endpoint", socket}, args...)...)
		if err != nil {
			return fmt.Errorf("无法确认 CRI 已清理，不自动重建: %w", err)
		}
		if len(bytes.TrimSpace(raw)) != 0 {
			return errors.New("CRI 仍存在容器或 Pod sandbox，不自动重建")
		}
	}
	return nil
}
