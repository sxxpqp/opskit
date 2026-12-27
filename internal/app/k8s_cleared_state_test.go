package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestKubeadmFreshNodeAfterReset(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"etc/kubernetes/manifests", "etc/kubernetes/pki", "var/lib/etcd"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := kubeadmFreshNodeAt(root); err != nil {
		t.Fatalf("empty kubeadm reset directories must not prevent init: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "etc/kubernetes/manifests/etcd.yaml"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := kubeadmFreshNodeAt(root); err == nil {
		t.Fatal("nonempty manifests accepted")
	}
}

func TestReconcileClearedMasterState(t *testing.T) {
	for _, tt := range []struct {
		name, residual, caHash, recoveryEndpoint string
		runtimeErr bool
		wantChanged, wantErr bool
	}{
		{"empty reset directories", "", "", "", false, true, false},
		{"certificate remains", "etc/kubernetes/pki/ca.crt", "", "", false, false, true},
		{"etcd database remains", "var/lib/etcd/member/snap/db", "", "", false, false, true},
		{"kubelet client certificate remains", "var/lib/kubelet/pki/kubelet-client.pem", "", "", false, false, true},
		{"known initialized cluster", "", "sha256:known", "", false, false, true},
		{"interrupted validated recovery", "", "", "192.168.10.10:6443", false, false, true},
		{"runtime not clear", "", "", "", true, false, true},
		{"existing admin.conf", "etc/kubernetes/admin.conf", "", "", false, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			for _, name := range []string{"etc/kubernetes/manifests", "etc/kubernetes/pki", "var/lib/etcd"} {
				if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if tt.residual != "" {
				path := filepath.Join(root, tt.residual)
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("existing"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			state := clusterNodeState{Setup: true, Started: true, Fingerprint: "old", CAHash: tt.caHash, RecoveryEndpoint: tt.recoveryEndpoint}
			calls := 0
			changed, err := reconcileClearedMasterState(&state, root, func() error {
				calls++
				if tt.runtimeErr {
					return errors.New("CRI still has a Pod")
				}
				return nil
			})
			if (err != nil) != tt.wantErr || changed != tt.wantChanged {
				t.Fatalf("changed=%v err=%v; want changed=%v error=%v", changed, err, tt.wantChanged, tt.wantErr)
			}
			if state.Started == tt.wantChanged || !state.Setup || state.Fingerprint != "old" || state.CAHash != tt.caHash {
				t.Fatalf("unexpected state: %+v", state)
			}
			if tt.wantChanged && calls != 1 {
				t.Fatal("cleared state not verified through CRI")
			}
		})
	}
}
