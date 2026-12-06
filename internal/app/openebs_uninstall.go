package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

const openEBSDeviceClaims = "blockdeviceclaims.openebs.io"

type openEBSClusterObject struct {
	Kind     string            `json:"kind"`
	Items    []json.RawMessage `json:"items"`
	Metadata struct {
		Name        string            `json:"name"`
		Namespace   string            `json:"namespace"`
		Annotations map[string]string `json:"annotations"`
	} `json:"metadata"`
	Provisioner string `json:"provisioner"`
	Spec        struct {
		StorageClassName string `json:"storageClassName"`
		CSI              struct {
			Driver string `json:"driver"`
		} `json:"csi"`
		Local struct {
			Path string `json:"path"`
		} `json:"local"`
		HostPath struct {
			Path string `json:"path"`
		} `json:"hostPath"`
	} `json:"spec"`
}

func isOpenEBSProvisioner(value string) bool {
	return strings.HasPrefix(value, "openebs.io/") || strings.HasSuffix(value, ".openebs.io") || strings.HasPrefix(value, "io.openebs.")
}

func openEBSInventory(kube func(...string) ([]byte, error), resource string, allNamespaces bool) ([]openEBSClusterObject, error) {
	args := []string{"get", resource, "-o", "json"}
	if allNamespaces {
		args = append(args, "--all-namespaces")
	}
	raw, err := kube(args...)
	if err != nil {
		return nil, err
	}
	var list struct {
		Items []openEBSClusterObject `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("读取 %s 清单: %w", resource, err)
	}
	if list.Items == nil {
		return nil, fmt.Errorf("读取 %s 清单失败：响应缺少 items", resource)
	}
	return list.Items, nil
}

func checkOpenEBSVolumes(kube func(...string) ([]byte, error), resources []openEBSResource) error {
	classes := map[string]bool{"openebs-hostpath": true, "openebs-device": true}
	for _, resource := range resources {
		if resource.Kind == "StorageClass" {
			classes[resource.Metadata.Name] = true
		}
	}
	storageClasses, err := openEBSInventory(kube, "storageclasses", false)
	if err != nil {
		return err
	}
	for _, sc := range storageClasses {
		if isOpenEBSProvisioner(sc.Provisioner) {
			classes[sc.Metadata.Name] = true
		}
	}
	var inUse []string
	for _, kind := range []string{"persistentvolumeclaims", "persistentvolumes"} {
		items, err := openEBSInventory(kube, kind, kind == "persistentvolumeclaims")
		if err != nil {
			return err
		}
		for _, item := range items {
			a := item.Metadata.Annotations
			if !classes[item.Spec.StorageClassName] &&
				!isOpenEBSProvisioner(a["pv.kubernetes.io/provisioned-by"]) &&
				!isOpenEBSProvisioner(a["volume.kubernetes.io/storage-provisioner"]) &&
				!isOpenEBSProvisioner(a["volume.beta.kubernetes.io/storage-provisioner"]) &&
				!isOpenEBSProvisioner(item.Spec.CSI.Driver) &&
				!strings.HasPrefix(item.Spec.Local.Path, "/var/openebs/") &&
				!strings.HasPrefix(item.Spec.HostPath.Path, "/var/openebs/") {
				continue
			}
			if kind == "persistentvolumeclaims" {
				inUse = append(inUse, "PVC "+item.Metadata.Namespace+"/"+item.Metadata.Name)
			} else {
				inUse = append(inUse, "PV "+item.Metadata.Name)
			}
		}
	}
	if len(inUse) != 0 {
		return fmt.Errorf("仍有 OpenEBS 卷，拒绝卸载；请先备份并迁移或清理: %s", strings.Join(inUse, "、"))
	}
	return nil
}

func uninstallOpenEBS(kube func(...string) ([]byte, error), resources []openEBSResource, dry bool, out io.Writer) error {
	if err := checkOpenEBSVolumes(kube, resources); err != nil {
		return err
	}
	var namespaced, clusterScoped []string
	for _, resource := range resources {
		if resource.Kind == "Namespace" {
			continue
		}
		name := resource.Metadata.Name
		ref := strings.ToLower(resource.Kind) + "/" + name
		switch resource.Kind {
		case "CustomResourceDefinition":
			if name != "blockdevices.openebs.io" && name != openEBSDeviceClaims {
				return fmt.Errorf("卸载清单包含非 NDM 的 CRD %s", name)
			}
		case "StorageClass":
			if !isOpenEBSProvisioner(resource.Provisioner) {
				return fmt.Errorf("卸载清单包含非 OpenEBS 存储类 %s", name)
			}
		default:
			if !strings.HasPrefix(name, "openebs-") {
				return fmt.Errorf("卸载清单包含非 OpenEBS 命名的对象 %s", ref)
			}
		}
		args := []string{"get", ref, "--ignore-not-found", "-o", "json"}
		if resource.Metadata.Namespace != "" {
			args = append(args, "-n", resource.Metadata.Namespace)
		}
		raw, err := kube(args...)
		if err != nil {
			return err
		}
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		var current openEBSClusterObject
		if err := json.Unmarshal(raw, &current); err != nil {
			return fmt.Errorf("读取 %s: %w", ref, err)
		}
		if current.Kind == "List" && current.Items != nil && len(current.Items) == 0 {
			continue
		}
		var applied openEBSResource
		if current.Metadata.Name != name || current.Metadata.Namespace != resource.Metadata.Namespace ||
			current.Metadata.Annotations["meta.helm.sh/release-name"] != "" ||
			json.Unmarshal([]byte(current.Metadata.Annotations["kubectl.kubernetes.io/last-applied-configuration"]), &applied) != nil ||
			applied.APIVersion != resource.APIVersion || applied.Kind != resource.Kind || applied.Metadata.Name != name || applied.Metadata.Namespace != resource.Metadata.Namespace ||
			(resource.Kind == "StorageClass" && current.Provisioner != resource.Provisioner) {
			return fmt.Errorf("%s 缺少匹配的 Operator 清单安装记录，拒绝卸载", ref)
		}
		if resource.Metadata.Namespace != "" {
			namespaced = append(namespaced, ref)
		} else {
			clusterScoped = append(clusterScoped, ref)
		}
		if name == openEBSDeviceClaims {
			claims, err := openEBSInventory(kube, openEBSDeviceClaims, true)
			if err != nil {
				return err
			}
			if len(claims) != 0 {
				return fmt.Errorf("仍有 BlockDeviceClaim %s/%s，拒绝卸载", claims[0].Metadata.Namespace, claims[0].Metadata.Name)
			}
		}
	}
	if len(namespaced)+len(clusterScoped) == 0 {
		fmt.Fprintln(out, "未发现该清单的 OpenEBS 组件。")
		return nil
	}
	for _, ref := range append(append([]string{}, namespaced...), clusterScoped...) {
		fmt.Fprintln(out, "卸载对象:", ref)
	}
	if dry {
		fmt.Fprintln(out, "仅预览：未删除资源。")
		return nil
	}
	for _, group := range []struct {
		refs      []string
		namespace string
	}{{namespaced, "openebs"}, {clusterScoped, ""}} {
		if len(group.refs) == 0 {
			continue
		}
		args := append([]string{"delete"}, group.refs...)
		args = append(args, "--ignore-not-found", "--wait=true", "--request-timeout=0")
		if group.namespace != "" {
			args = append(args, "-n", group.namespace)
		}
		result, err := kube(args...)
		fmt.Fprint(out, string(result))
		if err != nil {
			return errors.Join(errors.New("OpenEBS 卸载未完成；检查集群状态后可重试"), err)
		}
	}
	fmt.Fprintln(out, "OpenEBS Operator 组件已卸载；保留 openebs 命名空间和节点数据目录。")
	return nil
}
