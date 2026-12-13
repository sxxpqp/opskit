# Cilium 操作手册

测试环境用 kind 准备集群。生产环境从第二步开始，使用自己的 kubeconfig、API Server 端点和 Helm values。当前入口支持 Cilium 1.20.x 和 Kubernetes 1.24 及以上，适用于未安装 CNI、关闭 kube-proxy 且已为节点分配 Pod CIDR 的集群。

## 1. 创建 kind 测试集群

在已启动 Docker 的主机上运行：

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

生产使用相同的 `cilium install`，将 `--api-host` 和 `--api-port` 换成所有节点可直连的 API Server 地址和端口。安装完成后检查节点 Ready，以及 Cilium、CoreDNS 和 Hubble 的 Pod 状态。

## 3. 流量入口

`cilium install` 默认开启 Ingress 控制器，安装完成后即可配置 `ingressClassName: cilium`。只有升级前安装的 Release 才需要单独执行 `enable ingress`。

```bash
opskit cilium enable ingress --kubeconfig ./cilium-lab.kubeconfig
kubectl --kubeconfig ./cilium-lab.kubeconfig get ingressclass
```

Ingress 与 Envoy 的关系：Chart 的 `l7Proxy=true` 触发 `cilium-envoy` DaemonSet，每个节点都会运行一个 Envoy 实例；Ingress 控制器再把 Ingress 规则翻译成 Envoy 配置。因此安装后可在 `kube-system` 看到 `cilium-envoy` 与 `cilium` 的 Pod 数量一致。

入口 Service 默认使用 `shared` 负载均衡模式并固定为 `NodePort` 类型：所有 Ingress 共用 `kube-system/cilium-ingress` 一个入口，在无 LoadBalancer 实现的 kind 等环境中也能直接访问。

```bash
kubectl --kubeconfig ./cilium-lab.kubeconfig -n kube-system get svc cilium-ingress
kubectl --kubeconfig ./cilium-lab.kubeconfig -n kube-system get ds cilium-envoy
```

用 Ingress 的 `host` 请求任一节点的 NodePort 即可验证链路，响应由 Envoy 转发到后端 Service。

```bash
curl -H 'Host: demo.example.com' http://<节点IP>:<NodePort>/
```

使用 Gateway API 时，opskit 会安装标准 CRD，然后开启控制器。业务需要创建自己的 Gateway 和 HTTPRoute。`enable` 使用 `--reuse-values`，因此会保留 `install` 写入的入口模式、NodePort 类型和 API Server 地址；`--version` 必须与已部署 Release 一致，且该 Release 已开启 `kubeProxyReplacement` 和 `l7Proxy`。

```bash
opskit cilium enable gateway --kubeconfig ./cilium-lab.kubeconfig
kubectl --kubeconfig ./cilium-lab.kubeconfig get gatewayclass
kubectl --kubeconfig ./cilium-lab.kubeconfig get gateway,httproute -A
```

标准 CRD 清单同时包含 `ValidatingAdmissionPolicy` 等非 CRD 对象，这些对象没有 `Established` 条件；opskit 先只应用清单中的 CRD 并等待建立完成，再逐个应用其余对象，目标集群不支持的类型（如 Kubernetes 1.24 没有 `ValidatingAdmissionPolicy`）会跳过并提示，避免整份清单失败。

Kubernetes 1.26 以下同理不支持 Cilium Chart 自带的 `gateway.cilium.io` 校验策略，而该策略与 GatewayClass 由同一个 `gatewayAPI.gatewayClass.create` 开关控制。此时 opskit 关闭 Chart 的 GatewayClass 渲染并自行创建 `cilium` GatewayClass（已存在则跳过），保证低版本集群也能完成启用。

Gateway API 为每个 Gateway 生成 `cilium-gateway-<名称>` 的 LoadBalancer Service，因此需要集群能给出外部地址，否则 Gateway 保持 `PROGRAMMED=False`。可选方案：

- 已有 LoadBalancer 实现（云厂商 LB 或 MetalLB）。
- 使用 Cilium LB IPAM：创建 `CiliumLoadBalancerIPPool` 分配地址，或用 `io.cilium/lb-ipam-ips` 注解指定单个 IP。
- 无任何 LB 时仍可通过该 Service 分配的 NodePort 访问，但 Gateway 状态不会变为 `PROGRAMMED=True`。

入口的外部地址由集群的 LoadBalancer 或 Envoy 监听配置提供。默认 `shared` 模式配合 `NodePort` 入口在 kind 上无需 LoadBalancer 实现；若集群提供 LB，可用 `--values` 覆盖 `ingressController.loadbalancerMode` 与 `ingressController.service.type`。

更多参数、版本限制和配置示例见 [配置指南](configuration.md#cilium-安装)。
