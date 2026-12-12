package app

import (
	"bytes"
	"context"
	"runtime"
	"strings"
	"testing"
)

func TestHelmInstallPlan(t *testing.T) {
	t.Chdir(t.TempDir())
	var out bytes.Buffer
	code, err := Run(context.Background(), []string{"helm", "install", "--version", "v3.16.4", "--helm-download-base", "https://packages.example/helm", "--dry-run"}, &out, &out, "dev")
	want := "https://packages.example/helm/helm-v3.16.4-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	if runtime.GOOS == "windows" {
		want = strings.TrimSuffix(want, ".tar.gz") + ".zip"
	}
	if code != 0 || err != nil || !strings.Contains(out.String(), want) {
		t.Fatalf("want %s; got code=%d err=%v output=%s", want, code, err, out.String())
	}
}
