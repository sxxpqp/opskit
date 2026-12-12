package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/manager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type Manifest struct {
	SchemaVersion int       `json:"schema_version"`
	File          string    `json:"file"`
	Size          int64     `json:"size"`
	SHA256        string    `json:"sha256"`
	Created       time.Time `json:"created_at"`
	Upload        string    `json:"upload_status"`
	Key           string    `json:"remote_key,omitempty"`
}

type storage struct {
	bucket, key, endpoint, region                string
	provider, accessKey, secretKey, sessionToken string
	pathStyle                                    bool
}

func (s *storage) flags(f *pflag.FlagSet) {
	f.StringVar(&s.bucket, "bucket", "", "S3 bucket; enables upload")
	f.StringVar(&s.key, "key", "", "S3 object key (required for standalone upload)")
	f.StringVar(&s.endpoint, "s3-endpoint", "", "S3-compatible endpoint URL")
	f.StringVar(&s.region, "region", "us-east-1", "S3 region")
	f.BoolVar(&s.pathStyle, "path-style", false, "use path-style addressing")
}

func newDataCommand(ctx context.Context, command string, out, diag io.Writer) (*cobra.Command, error) {
	cmd := &cobra.Command{Use: strings.Fields(command)[1]}
	f := cmd.Flags()
	configPath := f.String("config", defaultConfigPath, "configuration file (default: current directory)")
	var s storage
	s.flags(f)
	defaultTimeout := time.Hour
	if strings.HasSuffix(command, "check") {
		defaultTimeout = 30 * time.Second
	}
	timeout := f.Duration("timeout", defaultTimeout, "total task timeout")
	var probeTimeout *time.Duration
	if command == "etcd check" {
		probeTimeout = f.Duration("probe-timeout", 5*time.Second, "per-member health and status timeout")
	}
	var binary, endpoint, dir, ca, cert, key *string
	if strings.HasPrefix(command, "etcd ") {
		binary = f.String("etcdctl", "etcdctl", "etcdctl executable")
		endpoint = f.String("endpoint", "", "single etcd endpoint; otherwise ETCDCTL_ENDPOINTS")
		dir = f.String("directory", "data/backups/etcd", "local backup directory")
		ca = f.String("cacert", "", "trusted etcd CA file")
		cert = f.String("cert", "", "etcd client certificate")
		key = f.String("key-file", "", "etcd client key")
	}
	bindCommand(cmd, func() (int, error) {
		requiredConfig := false
		f.Visit(func(v *pflag.Flag) {
			if v.Name == "config" {
				requiredConfig = true
			}
		})
		if err := loadConfig(*configPath, requiredConfig, f, &s); err != nil {
			return 2, err
		}
		if *timeout <= 0 {
			return 2, errors.New("timeout must be positive")
		}
		if command != "etcd check" && s.key != "" && s.bucket == "" {
			return 2, errors.New("S3 options require --bucket")
		}
		if command != "etcd check" && s.bucket != "" {
			if (s.provider == "minio" || s.provider == "custom") && s.endpoint == "" {
				return 2, fmt.Errorf("s3.%s.endpoint is required when bucket is set", s.provider)
			}
			if (s.accessKey == "") != (s.secretKey == "") || (s.sessionToken != "" && s.accessKey == "") {
				return 2, errors.New("S3 access_key and secret_key must be provided together; session_token requires both")
			}
		}
		ctx, cancel := context.WithTimeout(ctx, *timeout)
		defer cancel()
		if command == "s3 check" {
			if f.NArg() != 0 || s.bucket == "" {
				return 2, errors.New("s3 check requires a bucket and no positional arguments")
			}
			return s.check(ctx, out)
		}
		if command == "s3 upload" {
			if f.NArg() != 1 || s.bucket == "" || s.key == "" {
				return 2, errors.New("usage: opskit s3 upload --bucket BUCKET --key KEY [flags] FILE")
			}
			m, err := inspectContext(ctx, f.Arg(0))
			if err != nil {
				return taskError(ctx, err)
			}
			if err = s.upload(ctx, f.Arg(0), m.SHA256); err != nil {
				return 1, err
			}
			m.Upload = "verified-metadata"
			m.Key = s.key
			return 0, json.NewEncoder(out).Encode(m)
		}
		if f.NArg() != 0 {
			return 2, errors.New("unexpected positional arguments")
		}
		if (*cert == "") != (*key == "") {
			return 2, errors.New("--cert and --key-file must be supplied together")
		}
		if _, err := exec.LookPath(*binary); err != nil {
			return 3, fmt.Errorf("etcdctl dependency: %w", err)
		}
		if command == "etcd check" {
			if *probeTimeout <= 0 {
				return 2, errors.New("probe-timeout must be positive")
			}
			return checkEtcd(ctx, *binary, *endpoint, *ca, *cert, *key, *probeTimeout, out)
		}
		if err := os.MkdirAll(*dir, 0700); err != nil {
			return 1, err
		}
		task, err := os.MkdirTemp(*dir, time.Now().UTC().Format("20060102T150405Z")+"-")
		if err != nil {
			return 1, err
		}
		dest := filepath.Join(task, "snapshot.db")
		partial := dest + ".partial"
		a := []string{}
		for _, v := range [][2]string{{"--endpoints", *endpoint}, {"--cacert", *ca}, {"--cert", *cert}, {"--key", *key}} {
			if v[1] != "" {
				a = append(a, v[0], v[1])
			}
		}
		a = append(a, "snapshot", "save", partial)
		cmd := exec.CommandContext(ctx, *binary, a...)
		cmd.Stdout = diag
		// etcdctl diagnostics can include credential-bearing endpoint URLs or user info.
		// Do not forward raw stderr into logs or terminal output.
		cmd.Stderr = io.Discard
		if err = cmd.Run(); err != nil {
			return taskError(ctx, fmt.Errorf("snapshot failed (partial retained at %s); check etcd connectivity, TLS credentials and permissions", partial))
		}
		if err = os.Chmod(partial, 0600); err != nil {
			return 1, err
		}
		m, err := inspectContext(ctx, partial)
		if err != nil {
			return taskError(ctx, err)
		}
		if m.Size == 0 {
			return 1, errors.New("empty snapshot")
		}
		if err = os.Rename(partial, dest); err != nil {
			return 1, err
		}
		if code, err := s.finalizeBackup(ctx, "etcd", dest, &m); err != nil {
			return code, err
		}
		fmt.Fprintln(diag, "Local snapshot:", dest)
		return 0, json.NewEncoder(out).Encode(m)
	})
	return cmd, nil
}

func taskError(ctx context.Context, err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	if ctx.Err() != nil {
		return 4, ctx.Err()
	}
	return 1, err
}

type contextReader struct {
	ctx context.Context
	src io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}

func inspect(path string) (Manifest, error) {
	return inspectContext(context.Background(), path)
}

func inspectContext(ctx context.Context, path string) (Manifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return Manifest{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Manifest{}, err
	}
	if !info.Mode().IsRegular() {
		return Manifest{}, errors.New("source must be a regular file")
	}
	h := sha256.New()
	n, err := io.Copy(h, contextReader{ctx, f})
	return Manifest{SchemaVersion: 1, File: filepath.Base(path), Size: n, SHA256: hex.EncodeToString(h.Sum(nil)), Created: time.Now().UTC()}, err
}

func (s storage) finalizeBackup(ctx context.Context, engine, dest string, m *Manifest) (int, error) {
	task := filepath.Dir(dest)
	path := filepath.Join(task, "manifest.json")
	m.File = filepath.Base(dest)
	m.Upload = "not-requested"
	if s.bucket != "" {
		if s.key == "" {
			s.key = engine + "/" + filepath.Base(task) + "/" + m.File
		}
		m.Upload, m.Key = "pending", s.key
	}
	if err := writeManifest(path, *m); err != nil {
		return 1, err
	}
	if s.bucket == "" {
		return 0, nil
	}
	uploadFailed := func(object string) (int, error) {
		if err := ctx.Err(); err != nil {
			return 5, fmt.Errorf("本地备份保留在 %s，S3 上传中断: %w", dest, err)
		}
		m.Upload = "failed"
		if err := writeManifest(path, *m); err != nil {
			return 5, fmt.Errorf("本地备份保留在 %s，S3 %s上传或校验失败，更新本地清单失败: %w", dest, object, err)
		}
		return 5, fmt.Errorf("本地备份保留在 %s，S3 %s上传或校验失败，请检查目标对象、凭据、权限及连接", dest, object)
	}
	if err := s.upload(ctx, dest, m.SHA256); err != nil {
		return uploadFailed("数据对象")
	}

	// Keep the on-disk status pending until both remote objects pass HEAD.
	verified := *m
	verified.Upload = "verified-metadata"
	temp, checksum, err := stageManifest(path, verified)
	if err != nil {
		return 5, err
	}
	defer os.Remove(temp)
	s.key += ".manifest.json"
	if err := s.upload(ctx, temp, checksum); err != nil {
		return uploadFailed("清单")
	}
	if err := ctx.Err(); err != nil {
		return 5, err
	}
	if err := os.Rename(temp, path); err != nil {
		return 5, err
	}
	*m = verified
	return 0, nil
}

func writeManifest(path string, m Manifest) error {
	temp, _, err := stageManifest(path, m)
	if err != nil {
		return err
	}
	defer os.Remove(temp)
	return os.Rename(temp, path)
}

func stageManifest(path string, m Manifest) (string, string, error) {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return "", "", err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".manifest-*")
	if err != nil {
		return "", "", err
	}
	_, writeErr := temp.Write(b)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		os.Remove(temp.Name())
		return "", "", err
	}
	return temp.Name(), fmt.Sprintf("%x", sha256.Sum256(b)), nil
}
func (s storage) client(ctx context.Context) (*s3.Client, error) {
	options := []func(*config.LoadOptions) error{config.WithRegion(s.region)}
	if s.accessKey != "" {
		options = append(options, config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(s.accessKey, s.secretKey, s.sessionToken)))
	}
	cfg, err := config.LoadDefaultConfig(ctx, options...)
	if err != nil {
		return nil, err
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.UsePathStyle = s.pathStyle
		if s.endpoint != "" {
			o.BaseEndpoint = aws.String(s.endpoint)
		}
	})
	return client, nil
}

func (s storage) upload(ctx context.Context, path, checksum string) error {
	client, err := s.client(ctx)
	if err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	_, err = manager.NewUploader(client).Upload(ctx, &s3.PutObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(s.key), Body: f, IfNoneMatch: aws.String("*"), Metadata: map[string]string{"sha256": checksum}})
	if err != nil {
		return err
	}
	head, err := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(s.key)})
	if err != nil {
		return err
	}
	if aws.ToInt64(head.ContentLength) != info.Size() || head.Metadata["sha256"] != checksum {
		return errors.New("remote size or SHA-256 metadata mismatch")
	}
	return nil
}
