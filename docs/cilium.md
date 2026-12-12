# Cilium 操作手册

测试环境用 kind 准备集群。生产环境从第二步开始，使用自己的 kubeconfig、API Server 端点和 Helm values。当前入口支持 Cilium 1.20.x 和 Kubernetes 1.33～1.36，适用于未安装 CNI、关闭 kube-proxy 且已为节点分配 Pod CIDR 的集群。

## 1. 创建 kind 测试集群

先启动 Docker。如果使用了 `opskit config init` 生成的配置，请先将 `kind.version` 改为 `v0.31.0`，与下面安装的 kind 工具一致。`kind create --version` 指定的是节点的 Kubernetes 版本。

```bash
opskit kind install --version v0.31.0
opskit kubectl install --version v1.35.0
opskit kind create --name cilium-lab --version v1.35.0 \
  --cni cilium --kubeconfig ./cilium-lab.kubeconfig
```

集群创建后，节点在 Cilium 安装前可以处于 NotReady。所有后续命令都显式使用同一份 kubeconfig。

## 2. 从 Nexus 安装 Cilium

在 Nexus 创建名为 `cilium-helm` 的 **helm (proxy)** 仓库，Remote storage 填 `https://helm.cilium.io/`。如果仓库名或域名不同，在 opskit YAML 中设定 `cilium.chart_repo`，也可以传 `--chart-repo`。Gateway API 清单来源配置在 `cilium.gateway_crds_url`。节点需能拉取 Cilium、Envoy 和 Hubble 镜像，使用内网镜像时通过 `--values` 传入 Chart 镜像配置。

```bash
opskit helm install
opskit cilium install --kubeconfig ./cilium-lab.kubeconfig \
  --api-host cilium-lab-control-plane --dry-run
opskit cilium install --kubeconfig ./cilium-lab.kubeconfig \
  --api-host cilium-lab-control-plane
kubectl --kubeconfig ./cilium-lab.kubeconfig get nodes
kubectl --kubeconfig ./cilium-lab.kubeconfig -n kube-system get pods
```

生产使用相同的 `cilium install`。用 `--api-host` 指定所有节点可达的主机名或 IP，端口通过 `--api-port` 单独指定。`--dry-run` 检查输入和本地 values 文件路径，实际安装才会查询集群。

如果命令报告节点缺少 Pod CIDR，先在目标集群运行 `kubectl get nodes -o custom-columns=NAME:.metadata.name,CIDR:.spec.podCIDR,CIDRS:.spec.podCIDRs`，确认各节点均已分配网段后再重试。安装完成后检查节点 Ready，以及 Cilium、CoreDNS 和 Hubble 的 Pod 状态。

## 3. 开启流量入口

已有 Ingress 应用可开启 Cilium Ingress，随后配置 `ingressClassName: cilium`。

```bash
opskit cilium enable ingress --kubeconfig ./cilium-lab.kubeconfig
kubectl --kubeconfig ./cilium-lab.kubeconfig get ingressclass
```

使用 Gateway API 时，opskit 会安装标准 CRD，然后开启控制器。业务需要创建自己的 Gateway 和 HTTPRoute。

```bash
opskit cilium enable gateway --kubeconfig ./cilium-lab.kubeconfig
kubectl --kubeconfig ./cilium-lab.kubeconfig get gatewayclass
kubectl --kubeconfig ./cilium-lab.kubeconfig get gateway,httproute -A
```

入口的外部地址由集群的 LoadBalancer 或 Envoy 监听配置提供。kind 上若入口 Service 的外部地址一直显示 Pending，检查实验集群是否提供 LoadBalancer。

更多参数、版本限制和配置示例见 [配置指南](configuration.md#cilium-安装)。
