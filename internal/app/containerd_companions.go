package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Upstream's script/setup/install-cni selects this module at the release tag.
var containerdCNIRequirement = regexp.MustCompile(`(?m)^[ \t]*(?:#[ \t]+|require[ \t]+)?github\.com/containernetworking/plugins[ \t]+([^ \t\r\n]+)[ \t]*(?://[^\r\n]*)?\r?$`)

func resolveContainerdCompanions(ctx context.Context, base, version, runc, cni string, out io.Writer) (string, string, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
		return "", "", errors.New("companion-metadata-base 必须是无凭据、查询参数或片段的 HTTP(S) 根地址")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	tagRoot := strings.TrimRight(u.String(), "/") + "/containerd/containerd/" + version + "/"
	read := func(file, flag string) (string, error) {
		source := tagRoot + file
		fmt.Fprintf(out, "读取 containerd %s 配套元数据: %s\n", version, source)
		buf := runtimeDownloadBuffer{limit: 128 << 10}
		if err := download(ctx, source, &buf); err != nil {
			return "", fmt.Errorf("读取 containerd %s 配套元数据失败；可用 %s 显式指定版本: %w", version, flag, err)
		}
		return buf.String(), nil
	}
	if runc == "" {
		data, err := read("script/setup/runc-version", "--runc-version")
		if err != nil {
			return "", "", err
		}
		runc = strings.TrimSpace(data)
		if !versionPattern.MatchString(runc) {
			return "", "", fmt.Errorf("containerd %s 的上游 runc 元数据未给出正式 vX.Y.Z 版本；请用 --runc-version 指定", version)
		}
	}
	if cni == "" {
		data, err := read("vendor/modules.txt", "--cni-version")
		if err != nil {
			var fallbackErr error
			data, fallbackErr = read("go.mod", "--cni-version")
			if fallbackErr != nil {
				return "", "", errors.Join(err, fallbackErr)
			}
		}
		matches := containerdCNIRequirement.FindAllStringSubmatch(data, 2)
		if len(matches) != 1 || !versionPattern.MatchString(matches[0][1]) {
			return "", "", fmt.Errorf("containerd %s 的上游依赖清单未给出唯一的正式 CNI plugins 版本；请用 --cni-version 指定", version)
		}
		cni = matches[0][1]
	}
	return runc, cni, nil
}
