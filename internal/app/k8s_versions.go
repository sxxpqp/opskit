package app

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
)

const (
	containerdV1Default = "v1.7.28"
	containerdV2Default = "v2.2.6"
)

func containerdCompanionDefaults(version string) (runc, cni string) {
	switch version {
	case containerdV1Default:
		return "v1.3.3", "v1.9.1"
	case containerdV2Default:
		return "v1.3.6", "v1.9.1"
	default:
		return "", ""
	}
}

// Runtime defaults follow the Docker-bundled pairs in KubeKey's component
// matrix (snapshot 2026-10-19), within OpsKit's supported Kubernetes range.
// https://github.com/kubesphere/kubekey/blob/main/docs/en/installation/components.md
func applyClusterComponentDefaults(c *clusterSettings) error {
	minor, err := kubeadmMinor(c.Kubernetes.Version)
	if err != nil {
		return err
	}
	cri := map[int]string{24: "v1.24.2", 25: "v1.25.0", 26: "v1.26.1", 27: "v1.27.1", 28: "v1.28.0", 29: "v1.29.0", 30: "v1.30.1"}[minor]
	containerd, docker := containerdV1Default, "v28.5.2"
	if minor >= 30 {
		containerd, docker = containerdV2Default, "v29.6.2"
	}
	if c.Containerd.Version == "" {
		c.Containerd.Version = containerd
	}
	runc, cni := containerdCompanionDefaults(c.Containerd.Version)
	if runc == "" {
		runc, cni = containerdCompanionDefaults(containerd)
	}
	for _, item := range []struct {
		setting *versionSetting
		version string
	}{
		{&c.Runc, runc}, {&c.CRITools, cri},
		{&c.CNIPlugins, cni}, {&c.Docker, docker}, {&c.CRIDockerd, "v0.4.7"},
	} {
		if item.setting.Version == "" {
			item.setting.Version = item.version
		}
	}
	return nil
}

func checkConfiguredContainerd(kubeMinor int, version string) error {
	if !versionPattern.MatchString(version) {
		return fmt.Errorf("containerd 版本 %q 必须为完整的 vX.Y.Z", version)
	}
	return checkKubeadmContainerd(kubeMinor, version)
}

var installedContainerdVersion = regexp.MustCompile(`\bv?(\d+)\.(\d+)\.(\d+)\b`)

func checkKubeadmContainerd(kubeMinor int, text string) error {
	match := installedContainerdVersion.FindStringSubmatch(text)
	if len(match) != 4 {
		return errors.New("无法识别 containerd 版本")
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	patch, _ := strconv.Atoi(match[3])
	if major == 1 && (minor == 7 || (minor == 6 && (kubeMinor < 26 || patch >= 15))) {
		return nil
	}
	if major == 2 && kubeMinor >= 26 {
		return nil
	}
	return fmt.Errorf("Kubernetes 1.%d 与 containerd %s 的组合不在 opskit 支持范围；1.24/1.25 使用 containerd 1.6/1.7，1.26～1.30 支持 1.6.15+（1.6 系列）、1.7 和 2.x", kubeMinor, match[0])
}
