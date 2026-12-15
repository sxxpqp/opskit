# Cilium 操作手册

当前入口支持 Cilium 1.20.x 和 Kubernetes 1.24 及以上，适用于未安装 CNI、关闭 kube-proxy 且已为节点分配 Pod CIDR 的集群。下文按环境分成两种：kind 测试集群和标准 Kubernetes 集群。二者共用同一条 `cilium install`，差异在集群准备、API Server 地址、入口地址来源与验证方式。

## 通用准备

在 Nexus 创建名为 `cilium-helm` 的 **helm (proxy)** 仓库，Remote storage 填 `https://helm.cilium.io/`。如果仓库名或域名不同，在 opskit YAML 中设定 `cilium.chart_repo`，也可以传 `--chart-repo`。Gateway API 清单来源配置在 `cilium.gateway_crds_url`。节点需能拉取 Cilium、Envoy 和 Hubble 镜像，使用内网镜像时通过 `--values` 传入 Chart 镜像配置。

```bash
opskit helm install
```

`cilium install` 固定写入 `kubeProxyReplacement=true`、`ipam.mode=kubernetes`、Hubble Relay/UI，以及 `l7Proxy=true` 和默认开启的 Ingress 控制器（`shared` 模式 + `NodePort` 入口）。`l7Proxy=true` 会触发 `cilium-envoy` DaemonSet，每个节点运行一个 Envoy 实例；Ingress 控制器把 Ingress 规则翻译成 Envoy 配置，因此安装后 `kube-system` 中的 `cilium-envoy` 与 `cilium` Pod 数量一致。

入口 Service 默认使用 `shared` 负载均衡模式并固定为 `NodePort` 类型：所有 Ingress 共用 `kube-system/cilium-ingress` 一个入口，在没有 LoadBalancer 实现的集群上也能直接访问。只有升级前安装的旧 Release 才需要单独补齐入口：

```bash
opskit cilium enable ingress --kubeconfig <kubeconfig>
```

使用 Gateway API 时，opskit 会安装标准 CRD 再开启控制器，业务需要创建自己的 Gateway 和 HTTPRoute。`enable` 使用 `--reuse-values`，会保留 `install` 写入的入口模式、NodePort 类型和 API Server 地址；`--version` 必须与已部署 Release 一致，且该 Release 已开启 `kubeProxyReplacement` 和 `l7Proxy`。

```bash
opskit cilium enable gateway --kubeconfig <kubeconfig>
```

标准 CRD 清单同时包含 `ValidatingAdmissionPolicy` 等非 CRD 对象，这些对象没有 `Established` 条件；opskit 先只应用清单中的 CRD 并等待建立完成，再逐个应用其余对象，目标集群不支持的类型（如 Kubernetes 1.24 没有 `ValidatingAdmissionPolicy`）会跳过并提示，避免整份清单失败。

Kubernetes 1.26 以下同理不支持 Cilium Chart 自带的 `gateway.cilium.io` 校验策略，而该策略与 GatewayClass 由同一个 `gatewayAPI.gatewayClass.create` 开关控制。此时 opskit 关闭 Chart 的 GatewayClass 渲染并自行创建 `cilium` GatewayClass（已存在则跳过），保证低版本集群也能完成启用。

## 一、kind 测试集群

### 1. 创建集群

先启动 Docker。如果使用了 `opskit config init` 生成的配置，请先将 `kind.version` 改为 `v0.31.0`，与下面安装的 kind 工具一致。`kind create --version` 指定的是节点的 Kubernetes 版本。

```bash
opskit kind install --version v0.31.0
opskit kubectl install --version v1.35.0
opskit kind create --name cilium-lab --version v1.35.0 \
  --cni cilium --kubeconfig ./cilium-lab.kubeconfig
```

`--cni cilium` 会关闭 kindnet、kube-proxy 和默认的 Ingress NGINX。Cilium 安装前节点可以处于 NotReady，所有后续命令显式使用同一份 kubeconfig。

### 2. 安装 Cilium

`--api-host` 用 kind 控制平面容器的固定名称 `cilium-lab-control-plane`，`--api-port` 保持默认的 6443。

```bash
opskit cilium install --kubeconfig ./cilium-lab.kubeconfig \
  --api-host cilium-lab-control-plane --dry-run
opskit cilium install --kubeconfig ./cilium-lab.kubeconfig \
  --api-host cilium-lab-control-plane
kubectl --kubeconfig ./cilium-lab.kubeconfig get nodes
kubectl --kubeconfig ./cilium-lab.kubeconfig -n kube-system get pods
```

如果命令报告节点缺少 Pod CIDR，先在目标集群运行 `kubectl --kubeconfig ./cilium-lab.kubeconfig get nodes -o custom-columns=NAME:.metadata.name,CIDR:.spec.podCIDR,CIDRS:.spec.podCIDRs`，确认各节点均已分配网段后再重试。

### 3. Ingress 入口

kind 没有 LoadBalancer 实现，默认的 `shared` + `NodePort` 正好可用。查看入口 Service 的 NodePort：

```bash
kubectl --kubeconfig ./cilium-lab.kubeconfig -n kube-system get svc cilium-ingress
kubectl --kubeconfig ./cilium-lab.kubeconfig get ingressclass
kubectl --kubeconfig ./cilium-lab.kubeconfig -n kube-system get ds cilium-envoy
```

用 Ingress 的 `host` 请求任一节点的 NodePort 即可验证，响应由 Envoy 转发到后端 Service：

```bash
curl -H 'Host: demo.example.com' http://<节点IP>:<NodePort>/
```

kind 节点是 Docker 容器，`<节点IP>` 取 `kubectl get nodes -o wide` 中的 INTERNAL-IP（即容器 IP）。从宿主机以 Docker 网桥网关地址（如 `172.18.0.1`）作为源 IP 访问时，Cilium 1.20.x 在低版本 Kubernetes 上可能直接重置连接；改用宿主机上其他网桥地址或从集群内部 Pod 访问可正常返回 200，不影响集群内与其他外部源的链路。

### 4. Gateway API

```bash
opskit cilium enable gateway --kubeconfig ./cilium-lab.kubeconfig
kubectl --kubeconfig ./cilium-lab.kubeconfig get gatewayclass
kubectl --kubeconfig ./cilium-lab.kubeconfig get gateway,httproute -A
```

每个 Gateway 会生成 `cilium-gateway-<名称>` 的 LoadBalancer Service。kind 没有 LB，需用 Cilium LB IPAM 从 Docker 网桥网段分配一个空闲地址，Gateway 才会进入 `PROGRAMMED=True`：

```bash
kubectl --kubeconfig ./cilium-lab.kubeconfig apply -f - <<'EOF'
apiVersion: cilium.io/v2
kind: CiliumLoadBalancerIPPool
metadata:
  name: kind-pool
spec:
  blocks:
  - cidr: "172.18.0.101/32"
EOF
```

示例 CIDR 需与 kind 节点的 Docker 网桥网段一致，并避开已占用地址。也可用 `io.cilium/lb-ipam-ips` 注解给单个 Service 指定 IP。

### 5. 验证

```bash
kubectl --kubeconfig ./cilium-lab.kubeconfig -n <命名空间> get gateway <名称>
kubectl --kubeconfig ./cilium-lab.kubeconfig -n <命名空间> get httproute <名称>
kubectl --kubeconfig ./cilium-lab.kubeconfig -n <命名空间> exec deploy/<后端> -- wget -qO- http://<LB地址>/
```

监听器 `Programmed=True`、HTTPRoute 的 `Accepted` 与 `ResolvedRefs` 为 True 即表示链路就绪。

## 二、标准 Kubernetes 集群

### 1. 前置检查

- 未安装其他 CNI，且没有 kube-proxy DaemonSet；`cilium install` 只支持首次安装，检测到既有 CNI 或 kube-proxy 会直接退出。
- 每个节点已分配 Pod CIDR，且能直连 `--api-host` 指定的 API Server 地址和端口。
- 节点能拉取 Cilium、Envoy、Hubble 镜像；内网仓库通过 `--values` 覆盖镜像地址。

### 2. 安装 Cilium

使用自己的 kubeconfig，并把 `--api-host` 换成所有节点可直连的 API Server 地址（域名、VIP 或各节点可达的 IP），`--api-port` 默认 6443：

```bash
opskit cilium install --kubeconfig ./prod.kubeconfig \
  --api-host 10.0.0.10 --api-port 6443 --dry-run
opskit cilium install --kubeconfig ./prod.kubeconfig \
  --api-host 10.0.0.10 --api-port 6443 --values ./cilium-values.yaml
kubectl --kubeconfig ./prod.kubeconfig get nodes
kubectl --kubeconfig ./prod.kubeconfig -n kube-system get pods
```

安装完成后确认节点 Ready，以及 `cilium`、`cilium-envoy`、`cilium-operator`、`coredns` 和 Hubble 组件就绪。

### 3. Ingress 入口

默认的 `shared` + `NodePort` 可直接用节点 IP 访问。若集群已有 LoadBalancer 实现，用 `--values` 覆盖入口模式与 Service 类型，让入口拿到外部地址：

```yaml
ingressController:
  loadbalancerMode: shared
  service:
    type: LoadBalancer
```

```bash
kubectl --kubeconfig ./prod.kubeconfig -n kube-system get svc cilium-ingress
kubectl --kubeconfig ./prod.kubeconfig get ingressclass
```

外部地址就绪后可直接用域名访问；仍为 NodePort 时用 `curl -H 'Host: demo.example.com' http://<节点IP>:<NodePort>/` 验证。

### 4. Gateway API

```bash
opskit cilium enable gateway --kubeconfig ./prod.kubeconfig
kubectl --kubeconfig ./prod.kubeconfig get gatewayclass
```

每个 Gateway 生成的 LoadBalancer Service 需要外部地址，可选：

- 云厂商 LoadBalancer 或已部署的 MetalLB。
- Cilium LB IPAM：创建 `CiliumLoadBalancerIPPool` 指定地址段，或用 `io.cilium/lb-ipam-ips` 注解指定单个 IP。

无 LB 实现时 Gateway 保持 `PROGRAMMED=False`，仍可通过该 Service 分配的 NodePort 访问。

### 5. 验证

```bash
kubectl --kubeconfig ./prod.kubeconfig -n <命名空间> get gateway,httproute
kubectl --kubeconfig ./prod.kubeconfig -n <命名空间> describe gateway <名称>
```

确认监听器 `Programmed=True`、HTTPRoute `Accepted=True`，再从集群外请求 Gateway 地址或 Ingress 入口验证后端响应。

更多参数、版本限制和配置示例见 [配置指南](configuration.md#cilium-安装)。
