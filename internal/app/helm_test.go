package app

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"io/fs"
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

type helmTestEntry struct {
	name, body string
	mode       fs.FileMode
}

func helmTestArchive(t *testing.T, extension string, entries ...helmTestEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	if extension == ".zip" {
		w := zip.NewWriter(&buf)
		for _, entry := range entries {
			h := &zip.FileHeader{Name: entry.name, Method: zip.Store}
			h.SetMode(entry.mode)
			f, err := w.CreateHeader(h)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.Write([]byte(entry.body)); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	gz := gzip.NewWriter(&buf)
	w := tar.NewWriter(gz)
	for _, entry := range entries {
		h := &tar.Header{Name: entry.name, Typeflag: tar.TypeReg, Size: int64(len(entry.body)), Mode: int64(entry.mode.Perm())}
		if entry.mode&fs.ModeSymlink != 0 {
			h.Typeflag, h.Linkname, h.Size = tar.TypeSymlink, entry.body, 0
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := w.Write([]byte(entry.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUnpackHelm(t *testing.T) {
	for _, tc := range []struct{ extension, member string }{
		{".tar.gz", "linux-amd64/helm"},
		{".zip", "windows-amd64/helm.exe"},
	} {
		t.Run(tc.extension, func(t *testing.T) {
			target := helmTestEntry{tc.member, "helm-binary", 0755}
			other := helmTestEntry{strings.Replace(tc.member, "amd64", "arm64", 1), "another-platform", 0755}
			data := helmTestArchive(t, tc.extension, other, target, helmTestEntry{"README.md", "doc", 0644})
			got, err := unpackHelm(data, tc.member, tc.extension)
			if err != nil || string(got) != target.body {
				t.Errorf("wrong binary %q, err=%v", got, err)
			}
			for name, entries := range map[string][]helmTestEntry{
				"wrong platform": {other},
				"duplicate":      {target, target},
				"empty":          {{tc.member, "", 0755}},
				"symlink":        {{tc.member, other.name, fs.ModeSymlink}},
			} {
				if _, err := unpackHelm(helmTestArchive(t, tc.extension, entries...), tc.member, tc.extension); err == nil {
					t.Errorf("accepted %s", name)
				}
			}
			valid := helmTestArchive(t, tc.extension, target)
			if _, err := unpackHelm(valid[:len(valid)-1], tc.member, tc.extension); err == nil {
				t.Error("accepted truncated archive")
			}
			if tc.extension == ".zip" {
				valid[bytes.Index(valid, []byte(target.body))] ^= 1 // Stored ZIP entry.
			} else {
				valid[len(valid)-8] ^= 1 // Gzip CRC32 follows tar's end marker.
			}
			if _, err := unpackHelm(valid, tc.member, tc.extension); err == nil {
				t.Error("accepted corrupt archive")
			}
		})
	}
}

func TestUnpackHelmOversize(t *testing.T) {
	// Advertise an oversized file without allocating or decompressing its body.
	const size = (256 << 20) + 1
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if err := tar.NewWriter(gz).WriteHeader(&tar.Header{Name: "linux-amd64/helm", Size: size, Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := unpackHelm(buf.Bytes(), "linux-amd64/helm", ".tar.gz"); err == nil || !strings.Contains(err.Error(), "超限") {
		t.Fatalf("expected tar size rejection, got %v", err)
	}
	buf.Reset()
	w := zip.NewWriter(&buf)
	if _, err := w.CreateRaw(&zip.FileHeader{Name: "windows-amd64/helm.exe", UncompressedSize64: size}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := unpackHelm(buf.Bytes(), "windows-amd64/helm.exe", ".zip"); err == nil || !strings.Contains(err.Error(), "条目无效") {
		t.Fatalf("expected zip size rejection, got %v", err)
	}
}
