package app

import (
	"encoding/json"
	"errors"
	"time"
)

func defaultKubeBlocksStorageClass(kube func(...string) ([]byte, error)) (string, error) {
	raw, err := kube("get", "storageclasses", "-o", "json")
	if err != nil {
		return "", err
	}
	var classes struct {
		Items []struct {
			Metadata struct {
				Name              string
				Annotations       map[string]string
				CreationTimestamp time.Time
			}
		}
	}
	if err := json.Unmarshal(raw, &classes); err != nil {
		return "", err
	}
	var name string
	var newest time.Time
	for _, class := range classes.Items {
		m := class.Metadata
		if m.Name == "" || (m.Annotations["storageclass.kubernetes.io/is-default-class"] != "true" &&
			m.Annotations["storageclass.beta.kubernetes.io/is-default-class"] != "true") {
			continue
		}
		if name == "" || m.CreationTimestamp.After(newest) || (m.CreationTimestamp.Equal(newest) && m.Name < name) {
			name, newest = m.Name, m.CreationTimestamp
		}
	}
	if name == "" {
		return "", errors.New("集群没有默认 StorageClass；请用 --storage-class 或 kubeblocks.storage_class 指定")
	}
	return name, nil
}

// Reusing a Cluster keeps its original class even when the Kubernetes default changes.
func kubeBlocksStoredStorageClass(raw []byte, engine string) (string, error) {
	type component struct {
		VolumeClaimTemplates []struct {
			Name string
			Spec struct{ StorageClassName string }
		}
	}
	var cluster struct {
		Spec struct {
			ComponentSpecs []component
			Shardings      []struct{ Template component }
		}
	}
	if err := json.Unmarshal(raw, &cluster); err != nil {
		return "", err
	}
	components := cluster.Spec.ComponentSpecs
	if engine == "redis" && len(cluster.Spec.Shardings) != 0 {
		components = []component{cluster.Spec.Shardings[0].Template}
	}
	if len(components) == 1 {
		for _, volume := range components[0].VolumeClaimTemplates {
			if volume.Name == "data" {
				return volume.Spec.StorageClassName, nil
			}
		}
	}
	return "", errors.New("已有 Cluster 缺少预期的数据卷模板")
}
