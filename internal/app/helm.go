package app

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func newHelmInstallCommand(parent context.Context, out, diag io.Writer) (*cobra.Command, error) {
	defaults, err := defaultInstallSettings()
	if err != nil {
		return nil, err
	}
	cmd := &cobra.Command{Use: "install"}
	f := cmd.Flags()
	config := f.String("config", defaultConfigPath, "统一配置文件")
	version := f.String("version", defaults.Helm.Version, "Helm 完整版本 vX.Y.Z；对应 install.helm.version")
	base := f.String("helm-download-base", defaults.Helm.DownloadBase, "下载源根地址；对应 HELM_DOWNLOAD_BASE 环境变量和 install.helm.download_base 配置")
	binDir := f.String("bin-dir", "", "校验暂存目录；默认 ~/.local/share/opskit/helm/<版本>，校验后移入命令目录")
	linkDir := f.String("link-dir", "", "实体文件最终目录，权限 0755；优先复用 PATH 已有可写目录")
	downloads := f.String("download-dir", "", "统一下载目录；默认 ~/.opskit/downloads")
	dryRun := f.Bool("dry-run", false, "仅预览，不下载或安装")
	timeout := f.Duration("timeout", 5*time.Minute, "安装总超时")
	bindCommand(cmd, func() (int, error) {
		if f.NArg() != 0 || *timeout <= 0 {
			return 2, errors.New("多余参数或 timeout 无效")
		}
		c, err := commandConfig(f, *config)
		if err != nil {
			return 2, err
		}
		setConfigFlag(f, "version", c.Install.Helm.Version)
		setEnvFlag(f, "helm-download-base", "HELM_DOWNLOAD_BASE")
		setConfigFlag(f, "helm-download-base", c.Install.Helm.DownloadBase)
		setConfigFlag(f, "download-dir", c.Install.DownloadDir)
		if !versionPattern.MatchString(*version) {
			return 2, errors.New("Helm 版本须为 vX.Y.Z")
		}
		binary, extension := "helm", ".tar.gz"
		switch runtime.GOOS {
		case "linux", "darwin":
		case "windows":
			binary, extension = "helm.exe", ".zip"
		default:
			return 2, fmt.Errorf("Helm 安装暂不支持 %s", runtime.GOOS)
		}
		u, err := url.Parse(*base)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return 2, errors.New("helm-download-base 必须是无凭据、查询参数或片段的 HTTP(S) 根地址")
		}
		if *downloads == "" {
			*downloads, err = defaultDownloadDir()
			if err != nil {
				return 1, err
			}
		}
		if *binDir == "" {
			home, e := os.UserHomeDir()
			if e != nil {
				return 1, e
			}
			*binDir = filepath.Join(home, ".local", "share", "opskit", "helm", *version)
		}
		source := fmt.Sprintf("%s/helm-%s-%s-%s%s", strings.TrimRight(*base, "/"), *version, runtime.GOOS, runtime.GOARCH, extension)
		fmt.Fprintf(out, "helm install: %s (%s/%s)\n下载: %s\n下载目录: %s\n安装目录: %s\n", *version, runtime.GOOS, runtime.GOARCH, source, *downloads, *binDir)
		if *dryRun {
			fmt.Fprintln(out, "仅预览：未下载、安装或修改 PATH。")
			return 0, nil
		}
		if *linkDir == "" {
			*linkDir, err = defaultKindLinkDir()
			if err != nil {
				return 1, err
			}
		}
		ctx, cancel := context.WithTimeout(parent, *timeout)
		defer cancel()
		o := binaryInstallOptions{kindOptions: kindOptions{*version, *binDir, *base, runtime.GOOS, runtime.GOARCH, *downloads}, tool: "helm", binary: binary, source: source, checksumSuffix: ".sha256sum", verify: verifyHelm, unpack: func(data []byte) ([]byte, error) {
			return unpackHelm(data, runtime.GOOS+"-"+runtime.GOARCH+"/"+binary, extension)
		}}
		if err = installVerifiedBinary(ctx, o, out); err != nil {
			return 1, err
		}
		if err = exposeTool(filepath.Join(*binDir, binary), *linkDir, "helm", out); err != nil {
			return 1, err
		}
		if err = verifyToolCommand(ctx, *linkDir, "helm", binary, *version, verifyHelm, out); err != nil {
			return 1, err
		}
		return 0, nil
	})
	return cmd, nil
}

func verifyHelm(ctx context.Context, executable, version string) error {
	output, err := commandOutput(ctx, nil, executable, "version", "--template", "{{.Version}}")
	if err != nil {
		return fmt.Errorf("验证 Helm 版本: %w", err)
	}
	if strings.TrimSpace(string(output)) != version {
		return fmt.Errorf("Helm 版本不匹配: 期望 %s，实际 %q", version, strings.TrimSpace(string(output)))
	}
	return nil
}

func unpackHelm(data []byte, member, extension string) ([]byte, error) {
	if extension == ".tar.gz" {
		files, err := readTarGzipFiles(data, member)
		if err != nil {
			return nil, err
		}
		if binary := files[member]; len(binary) > 0 {
			return binary, nil
		}
		return nil, fmt.Errorf("Helm 归档缺少 %s", member)
	}
	if extension != ".zip" {
		return nil, fmt.Errorf("不支持的 Helm 归档格式: %s", extension)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	var binary []byte
	for _, file := range archive.File {
		if file.Name != member {
			continue
		}
		if binary != nil || !file.Mode().IsRegular() || file.UncompressedSize64 == 0 || file.UncompressedSize64 > 256<<20 {
			return nil, fmt.Errorf("Helm 归档条目无效: %s", member)
		}
		reader, err := file.Open()
		if err != nil {
			return nil, err
		}
		binary, err = io.ReadAll(io.LimitReader(reader, (256<<20)+1))
		closeErr := reader.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if uint64(len(binary)) != file.UncompressedSize64 {
			return nil, fmt.Errorf("Helm 归档条目大小不匹配: %s", member)
		}
	}
	if binary == nil {
		return nil, fmt.Errorf("Helm 归档缺少 %s", member)
	}
	return binary, nil
}
