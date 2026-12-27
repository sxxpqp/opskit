package app

import "testing"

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
