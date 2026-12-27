package app

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func TestClusterFingerprintRecovery(t *testing.T) {
	c := clusterTestConfig(t, true).K8s
	c.ControlPlaneEndpoint.Address = "192.168.10.10"
	c.ControlPlaneEndpoint.Port = 6443
	oldFingerprint := clusterFingerprint(c)
	c.ControlPlaneEndpoint.Address = "172.16.0.34"
	plan := clusterNodePlan{Address: "172.16.0.34", Master: true}
	oldEndpoint := "192.168.10.10:6443"
	for _, tt := range []struct {
		name string
		state clusterNodeState
		master bool
		changeNetwork bool
		wantResume bool
		wantErr bool
	}{
		{"unstarted setup", clusterNodeState{Fingerprint: oldFingerprint, Setup: true}, false, false, false, false},
		{"early master endpoint correction", clusterNodeState{Fingerprint: oldFingerprint, Setup: true, Started: true}, true, false, true, false},
		{"initialized master", clusterNodeState{Fingerprint: oldFingerprint, Setup: true, Started: true, CAHash: "sha256:recorded"}, true, false, false, true},
		{"started worker", clusterNodeState{Fingerprint: oldFingerprint, Setup: true, Started: true}, false, false, false, true},
		{"also changes network", clusterNodeState{Fingerprint: oldFingerprint, Setup: true, Started: true}, true, true, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg, node := c, plan
			node.Master = tt.master
			if tt.changeNetwork {
				cfg.Network.PodSubnet = "10.123.0.0/16"
			}
			resume, err := planClusterFingerprintRecovery(tt.state, cfg, node, oldEndpoint)
			if (err != nil) != tt.wantErr || resume != tt.wantResume {
				t.Fatalf("resume=%v err=%v; want resume=%v error=%v", resume, err, tt.wantResume, tt.wantErr)
			}
		})
	}
}

func TestVerifyEarlyClusterAPI(t *testing.T) {
	c := clusterTestConfig(t, true).K8s
	c.ControlPlaneEndpoint.Address, c.ControlPlaneEndpoint.Port = "172.16.0.34", 6443
	c.Kubernetes.Version, c.Network.PodSubnet, c.Network.ServiceSubnet = "v1.24.7", "10.244.0.0/16", "10.96.0.0/12"
	plan := clusterNodePlan{Host: "master1", Address: "172.16.0.34", Master: true}
	cm := `{"data":{"ClusterConfiguration":"controlPlaneEndpoint: 172.16.0.34:6443\nkubernetesVersion: v1.24.7\nnetworking:\n  podSubnet: 10.244.0.0/16\n  serviceSubnet: 10.96.0.0/12\n"}}`
	for _, tt := range []struct {
		name, ready, configMap, nodes string
		pending, wantErr bool
	}{
		{"before wait-control-plane", "ok", "", `{"items":[]}`, false, false},
		{"initialized API", "ok", cm, `{"items":[]}`, false, true},
		{"already registered master", "ok", "", `{"items":[{"metadata":{"name":"master1"}}]}`, false, true},
		{"unknown API health", "", "", `{"items":[]}`, false, true},
		{"unknown node list", "ok", "", `{}`, false, true},
		{"interrupted verified recovery", "ok", cm, `{"items":[{"metadata":{"name":"master1"}}]}`, true, false},
		{"unexpected worker", "ok", cm, `{"items":[{"metadata":{"name":"worker1"}}]}`, true, true},
		{"unexpected configmap", "ok", `{"data":{"ClusterConfiguration":"controlPlaneEndpoint: old.example:6443"}}`, `{"items":[]}`, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			kube := func(args ...string) ([]byte, error) {
				switch {
				case reflect.DeepEqual(args, []string{"get", "--raw=/readyz"}):
					if tt.ready == "" {
						return nil, errors.New("API timeout")
					}
					return []byte(tt.ready), nil
				case reflect.DeepEqual(args, []string{"version", "--output=json"}):
					return []byte(`{"serverVersion":{"gitVersion":"v1.24.7"}}`), nil
				case reflect.DeepEqual(args, []string{"get", "configmap", "kubeadm-config", "-n", "kube-system", "--ignore-not-found", "-o", "json"}):
					return []byte(tt.configMap), nil
				case reflect.DeepEqual(args, []string{"get", "nodes", "-o", "json"}):
					return []byte(tt.nodes), nil
				default:
					return nil, fmt.Errorf("unexpected kubectl arguments: %v", args)
				}
			}
			err := verifyEarlyClusterAPI(kube, c, plan, tt.pending)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err=%v, want error=%v", err, tt.wantErr)
			}
		})
	}
}
