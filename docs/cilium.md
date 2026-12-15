# Cilium 操作手册

OpsKit 首次安装入口支持 Cilium 1.20.x 和 Kubernetes 1.24 及以上，适用于未安装 CNI、关闭 kube-proxy 且已为节点分配 Pod CIDR 的集群。下文按环境分成两种：kind 测试集群和标准 Kubernetes 集群。二者共用同一条 `cilium install`，差异在集群准备、API Server 地址、入口地址来源与验证方式。

**直接使用 Helm** → [首次安装或升级现有 Release](#用-helm-部署-cilium) · [NodePort](#配置-nodeport) · [LoadBalancer](#配置-loadbalancer) · [hostNetwork](#配置-hostnetwork) · [HTTP 验证](#三开启和验证-ingress)

## 通用准备

在 Nexus 创建名为 `cilium-helm` 的 **helm (proxy)** 仓库，Remote storage 填 `https://helm.cilium.io/`。如果仓库名或域名不同，在 opskit YAML 中设定 `cilium.chart_repo`，也可以传 `--chart-repo`。Gateway API 清单来源配置在 `cilium.gateway_crds_url`。节点需能拉取 Cilium、Envoy 和 Hubble 镜像，使用内网镜像时通过 `--values` 传入 Chart 镜像配置。

```bash
opskit helm install
```

`cilium install` 固定写入 `kubeProxyReplacement=true`、`ipam.mode=kubernetes`、Hubble Relay/UI，以及 `l7Proxy=true` 和默认开启的 Ingress 控制器（`shared` 模式 + `NodePort` 入口）。`l7Proxy=true` 会触发 `cilium-envoy` DaemonSet，每个节点运行一个 Envoy 实例；Ingress 控制器把 Ingress 规则翻译成 Envoy 配置，因此安装后 `kube-system` 中的 `cilium-envoy` 与 `cilium` Pod 数量一致。

新装默认共用 `kube-system/cilium-ingress`。已有集群如何开启控制器、部署测试应用并验证 HTTP 路由，见[开启和验证 Ingress](#三开启和验证-ingress)。可直接跳到 [NodePort](#nodeport)、[LoadBalancer](#loadbalancer) 或 [hostNetwork](#hostnetwork) 查看切换方法。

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

按[开启和验证 Ingress](#三开启和验证-ingress)设置 `KC=./cilium-lab.kubeconfig`，部署示例后端，然后按 [NodePort](#nodeport) 验证。Docker Desktop 用户可直接使用临时 Pod 测试。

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

按[开启和验证 Ingress](#三开启和验证-ingress)设置 `KC=./prod.kubeconfig`，选择节点端口、外部负载均衡或节点直接监听。安装参数固定了 NodePort，单独在 values 文件里修改 Service 类型不会生效。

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

## 用 Helm 部署 Cilium

OpsKit 把 Cilium 安装为 `kube-system` 命名空间里的 Helm Release `cilium`。**已经用 OpsKit 装过的集群，按下面步骤选入口，然后直接走 [B 现有集群](#b-现有集群)**。不要卸载 CNI 或再次执行 `helm install`。新集群可以跳过 OpsKit 的安装命令，直接走 [A 首次安装](#a-首次安装)。

### 先确认目标集群

以下命令在仓库根目录的同一个 Bash 终端运行。准备好 Helm、kubectl 和[示例文件](examples/cilium/)。`REPO` 对应 OpsKit 配置的 `cilium.chart_repo`，可改成实际使用的 Helm 仓库。

```bash
KC=./prod.kubeconfig  # kind 改用 ./cilium-lab.kubeconfig
VER=1.20.5
REPO=https://nexus.sxxpqp.top/repository/cilium-helm/
DIR=docs/examples/cilium
k() { kubectl --kubeconfig "$KC" "$@"; }
h() { helm --kubeconfig "$KC" -n kube-system "$@"; }
k config current-context
k get nodes -o wide
h list --all --filter '^cilium$'
```

### 选择一种入口

三种配置都启用 `ingressController.enabled=true`，所有使用共享模式的业务 Ingress 共用入口。只执行选中方案的 Bash 块，保存 `MODE` 数组供下面的安装或升级命令使用。YAML 展示的是随仓库提供的文件内容，无需手工重写。

| 方案 | kube-system/cilium-ingress 类型 | 外部客户端访问 | 谁提供入口 |
|---|---|---|---|
| [NodePort](#配置-nodeport) | NodePort | 节点 IP:分配的端口 | Cilium 的 Service 转发 |
| [LoadBalancer](#配置-loadbalancer) | LoadBalancer | VIP 或域名:80/443 | 云 LB、MetalLB 或 Cilium LB IPAM + L2 |
| [hostNetwork](#配置-hostnetwork) | ClusterIP | 指定节点 IP:8080 | 节点上的 Envoy 直接监听 |

#### 配置 NodePort

和 OpsKit 首次安装的行为一致，无需外部 LB。默认由 Kubernetes 为 HTTP 和 HTTPS 分配端口。若前置负载均衡器需要固定后端端口，在 [nodeport.yaml](examples/cilium/nodeport.yaml) 中取消两行注释，确保端口在允许范围内且未占用。

```yaml
ingressController:
  enabled: true
  loadbalancerMode: shared
  hostNetwork:
    enabled: false
  service:
    type: NodePort
    # 默认自动分配。需要固定端口时，先确认端口可用再取消注释。
    # insecureNodePort: 30080
    # secureNodePort: 30443
```

```bash
MODE=(-f "$DIR/nodeport.yaml" --wait)
```

#### 配置 LoadBalancer

[loadbalancer.yaml](examples/cilium/loadbalancer.yaml) 让共享 Service 申请外部地址。**已有云 LB 或 MetalLB** 时，确认控制器有可分配的地址，只用这一份入口文件。

```yaml
ingressController:
  enabled: true
  loadbalancerMode: shared
  hostNetwork:
    enabled: false
  service:
    type: LoadBalancer
    externalTrafficPolicy: Cluster
```

```bash
MODE=(-f "$DIR/loadbalancer.yaml" --wait)
```

**没有现成 LB 的裸机局域网**，改用以下组合。这个组合省略 `--wait`，以免 Helm 等待尚未分配的 VIP。需手动完成部署后检查。第二份文件 [l2.yaml](examples/cilium/l2.yaml) 开启 L2 通告并为共享 Service 加标签。安装或升级完成后，还要[部署地址池和通告策略](#loadbalancer)。不要让多个控制器管理同一 VIP。

```yaml
# 仅自建 Cilium L2 入口使用，叠加在 loadbalancer.yaml 之后。
l2announcements:
  enabled: true
ingressController:
  service:
    labels:
      opskit-ingress: public
```

```bash
MODE=(-f "$DIR/loadbalancer.yaml" -f "$DIR/l2.yaml")
```

#### 配置 hostNetwork

[hostnetwork.yaml](examples/cilium/hostnetwork.yaml) 让 Envoy 仅在匹配标签的节点上监听 8080。这里的 hostNetwork 是 Ingress 监听模式。[Chart 1.20.5 的 Service 模板](https://github.com/cilium/cilium/blob/v1.20.5/install/kubernetes/cilium/templates/cilium-ingress-service.yaml) 会将共享 Service 渲染为 ClusterIP，外部请求直接发给节点。先确认端口空闲、防火墙允许预期来源。多个节点可打同样的标签。

```yaml
ingressController:
  enabled: true
  loadbalancerMode: shared
  hostNetwork:
    enabled: true
    sharedListenerPort: 8080
    nodes:
      matchLabels:
        opskit-ingress: edge
```

```bash
NODE=worker-01  # 换成实际节点名
k label node "$NODE" opskit-ingress=edge
k get nodes -l opskit-ingress=edge
MODE=(-f "$DIR/hostnetwork.yaml" --wait)
```

### A 首次安装

仅用于无 CNI、无 kube-proxy 的新集群。直接执行 Helm 时需要自己完成 OpsKit 原本执行的预检。确认节点已注册，每个节点已有 Pod CIDR，所有节点都能访问 API Server。若发现已有 CNI 或 kube-proxy，请先停止并评估迁移方案。

```bash
k get ds -A
k get nodes -o custom-columns=NAME:.metadata.name,CIDR:.spec.podCIDR,CIDRS:.spec.podCIDRs
```

[base.yaml](examples/cilium/base.yaml) 复用 OpsKit 的基础参数。API Server 的主机与端口分开传入，避免使用依赖尚未建立的集群 Service 网络的地址。`gatewayAPI.enabled=false` 只用于初装，Ingress 不依赖 Gateway API。

```yaml
# 仅首次安装使用。k8sServiceHost 和 k8sServicePort 由命令传入。
kubeProxyReplacement: true
ipam:
  mode: kubernetes
hubble:
  relay:
    enabled: true
  ui:
    enabled: true
l7Proxy: true
gatewayAPI:
  enabled: false
```

```bash
API_HOST=10.0.0.10  # 替换为节点可直连的地址，kind 示例用 cilium-lab-control-plane
API_PORT=6443
helm install cilium cilium --repo "$REPO" --version "$VER" \
  --kubeconfig "$KC" -n kube-system \
  -f "$DIR/base.yaml" "${MODE[@]:?请先选择入口配置}" \
  --set-string k8sServiceHost="$API_HOST" --set k8sServicePort="$API_PORT" \
  --timeout 10m
```

成功后跳过 B，执行[部署后检查](#部署后检查)。裸机 L2 方案先等 Cilium CRD 建立，再创建地址池和通告策略。

### B 现有集群

OpsKit 默认已开启共享 NodePort，保持默认时可直接验证。切换入口或补开 Ingress 前，检查当前版本、修订号及已有配置。`VER` 必须与 CHART 列中 `cilium-` 后的版本相同。以下示例适用于已启用 `kubeProxyReplacement` 和 `l7Proxy` 的 1.20.5 集群。

```bash
h history cilium
h get values cilium --all -o yaml | grep -E '^(kubeProxyReplacement|l7Proxy|k8sServiceHost|k8sServicePort):'
h get values cilium --all -o yaml | grep -A 65 '^ingressController:'
```

**升级只传入口文件**。`--reuse-values` 保留现有 API Server、IPAM、Hubble 和 Gateway API 等配置，再以新文件覆盖入口参数。切换会影响所有共享入口，可能改变外部地址、端口并触发滚动更新。记录原修订号并安排维护窗口。GitOps 管理的集群应同步修改其配置源。

```bash
helm upgrade cilium cilium --repo "$REPO" --version "$VER" \
  --kubeconfig "$KC" -n kube-system --reuse-values \
  "${MODE[@]:?请先选择入口配置}" \
  --set rollOutCiliumPods=true,operator.rollOutPods=true \
  --timeout 10m
```

从自建 L2 切换到其他 LB 控制器时，先核查并解除原来的 VIP 策略和 Service 标签，防止两个控制器争用地址。`--reuse-values` 会保留未显式覆盖的旧参数，包括固定 NodePort 和 L2 开关。若要完全还原上一次配置，按文末步骤回滚。

### 部署后检查

```bash
h status cilium
k wait --for=condition=Ready nodes --all --timeout=10m
k -n kube-system rollout status deployment/coredns --timeout=10m
k -n kube-system rollout status deployment/cilium-operator --timeout=5m
k -n kube-system rollout status ds/cilium --timeout=5m
k -n kube-system rollout status ds/cilium-envoy --timeout=5m
k get ingressclass cilium -o jsonpath='{.spec.controller}{"\n"}'
k -n kube-system get svc cilium-ingress -o wide
```

IngressClass 应显示 `cilium.io/ingress-controller`。对照上表检查 Service 类型。裸机 L2 方案的外部地址此时可能仍为 `<pending>`，继续按下文配置 VIP。接下来要创建业务路由并实际请求后端。

## 三、开启和验证 Ingress

在同一个终端使用[目标集群设置](#先确认目标集群)中的 `KC`、`VER`、`REPO` 和 Bash 函数。Helm 示例已开启 Ingress，直接部署测试应用即可。只用 Ingress 时无需安装 Gateway API 或 Ingress NGINX。

### 1. 已有 Release 补开 Ingress

新装默认已开启。已有 Release 的 `ingressController.enabled=false` 时，确认 `kubeProxyReplacement` 和 `l7Proxy` 都是 `true`，再执行下面两条命令。预演只检查参数，实际执行才检查 Release。

```bash
opskit cilium enable ingress --kubeconfig "$KC" --version "$VER" --chart-repo "$REPO" --dry-run
opskit cilium enable ingress --kubeconfig "$KC" --version "$VER" --chart-repo "$REPO"
```

`enable ingress` 保留已有模式。旧 Release 若用 `dedicated`，每条 Ingress 可能有独立 Service，需先用上文的 Helm 升级命令切到 `shared` 才能按共享入口验证。hostNetwork 模式下共享 Service 为 ClusterIP。

```bash
k -n kube-system rollout status deployment/cilium-operator --timeout=5m
k -n kube-system rollout status ds/cilium --timeout=5m
k -n kube-system rollout status ds/cilium-envoy --timeout=5m
k get ingressclass cilium -o jsonpath='{.spec.controller}{"\n"}'
```

应看到控制器 `cilium.io/ingress-controller`。单独部署 Envoy 的集群才有 `cilium-envoy` DaemonSet。

### 2. 部署一个可识别的 HTTP 后端

先确认 `ingress-check` 命名空间未被占用。以下示例创建单独的 Deployment、ClusterIP Service 和 Ingress。域名 `demo.example.com` 通过请求头匹配，无需修改 DNS。

```bash
k create namespace ingress-check
k -n ingress-check apply -f - <<'EOF'
apiVersion: apps/v1
kind: Deployment
metadata:
  name: echo
spec:
  replicas: 1
  selector:
    matchLabels:
      app: ingress-check
  template:
    metadata:
      labels:
        app: ingress-check
    spec:
      containers:
        - name: echo
          image: hashicorp/http-echo:1.0.0
          args: ["-listen=:5678", "-text=opskit-ingress-ok"]
EOF
k -n ingress-check expose deployment echo --port=80 --target-port=5678
k -n ingress-check rollout status deployment/echo --timeout=2m
k -n ingress-check apply -f - <<'EOF'
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: echo
spec:
  ingressClassName: cilium
  rules:
    - host: demo.example.com
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: echo
                port:
                  number: 80
EOF
k -n ingress-check get ingress,svc,endpointslices
```

每种入口都用同一条路由检验。在能访问目标地址的机器上定义下面的函数，只有 HTTP 200 且响应正文匹配才算通过。

```bash
check_ingress() {
  local result
  result=$(curl --noproxy '*' -sS --max-time 10 -H 'Host: demo.example.com' \
    -w '|%{http_code}' "http://$1/") || return 1
  printf '%s\n' "$result"
  test "$(printf '%s' "$result" | tr -d '\r\n')" = "opskit-ingress-ok|200"
}
```

### NodePort

默认安装或使用 [NodePort 配置](#配置-nodeport) 后，查找 **HTTP 80 对应的 nodePort**，不要把 Service 的 80 或 HTTPS 的端口当作 HTTP NodePort。

```bash
k -n kube-system get svc cilium-ingress -o wide
PORT=$(k -n kube-system get svc cilium-ingress -o jsonpath='{.spec.ports[?(@.port==80)].nodePort}')
k get nodes -o wide
NODE_IP=$(k get nodes -o jsonpath='{.items[0].status.addresses[?(@.type=="InternalIP")].address}')
check_ingress "$NODE_IP:$PORT"
```

示例取第一个节点的 IPv4 地址，可换成客户端能到达的节点。

kind 在 Docker Desktop 上通常不能从宿主机直连节点容器 IP，可从集群内临时 Pod 请求相同的节点地址。看到 `opskit-ingress-ok` 说明 Pod 到入口的链路通了，外部访问仍需单独验证。

```bash
k -n ingress-check run probe --rm -i --restart=Never --image=curlimages/curl:8.12.1 -- \
  -fsS --max-time 10 -H 'Host: demo.example.com' "http://$NODE_IP:$PORT/"
```

### LoadBalancer

使用[LoadBalancer 配置](#配置-loadbalancer)后，已有云 LB 或 MetalLB 的集群直接跳到本节末尾验证地址。仅 Cilium 自建 L2 方案需要以下额外资源。

**裸机局域网没有 LB** 时，可用 Cilium 自带的 LB IPAM 分配 VIP，再用 L2 Announcements 让同一二层网络中的客户端通过 ARP 找到它。只建地址池不能保证外部可达。跨网段需有到 VIP 的路由，或另外配置 BGP。

1. 先确认节点网卡接入同一二层网络，选一个与节点同网段、已预留、未被占用且不在 DHCP 动态范围内的 IPv4。替换下面的示例 `192.168.10.240/32`。检查现有地址池和通告策略，避免重叠。示例使用专用 Service 标签限制范围。
2. 使用 [vip.yaml](examples/cilium/vip.yaml) 修改地址后执行 `k apply -f "$DIR/vip.yaml"`，或替换下面命令中的示例地址并执行。先确认上面的 Helm 命令已开启 L2，且共享 Service 带有标签 `opskit-ingress=public`。L2 要求 `kubeProxyReplacement=true`，使用 `externalTrafficPolicy=Cluster`。开启 L2 会对集群已有匹配策略生效。

```bash
k -n kube-system get svc cilium-ingress --show-labels
k get ciliumloadbalancerippools,ciliuml2announcementpolicies
k apply -f - <<'EOF'
apiVersion: cilium.io/v2
kind: CiliumLoadBalancerIPPool
metadata:
  name: ingress-vip
spec:
  blocks:
    - cidr: 192.168.10.240/32
  serviceSelector:
    matchLabels:
      opskit-ingress: public
---
apiVersion: cilium.io/v2alpha1
kind: CiliumL2AnnouncementPolicy
metadata:
  name: ingress-lan
spec:
  serviceSelector:
    matchLabels:
      opskit-ingress: public
  loadBalancerIPs: true
EOF
k get ciliumloadbalancerippools
k -n kube-system get leases | grep cilium-l2
```

**验证两种 LB**。等 `EXTERNAL-IP` 从 `<pending>` 变成 IP 或主机名，再从可到达该地址的客户端发请求。局域网 L2 模式应从另一台同网段机器验证，不要只在集群节点上测。

```bash
k -n kube-system get svc cilium-ingress -o wide
LB=$(k -n kube-system get svc cilium-ingress -o jsonpath='{.status.loadBalancer.ingress[0].ip}{.status.loadBalancer.ingress[0].hostname}')
test -n "$LB" && check_ingress "$LB:80"
```

### hostNetwork

使用 [hostNetwork 配置](#配置-hostnetwork) 后，检查被选中的节点。这里用前面设置的 `NODE`。低于 1024 的端口需要另配 Envoy 的 `NET_BIND_SERVICE` 权限。

```bash
k get nodes -l opskit-ingress=edge -o wide
NODE_IP=$(k get node "$NODE" -o jsonpath='{.status.addresses[?(@.type=="InternalIP")].address}')
check_ingress "$NODE_IP:8080"
```

这里不再查 `cilium-ingress` 的 NodePort。kind 的节点网络指容器网络，宿主机的 `127.0.0.1:8080` 不会因此自动映射到节点。

### 排查与清理

| 现象 | 先检查 |
|---|---|
| NodePort 模式 Ingress 的 ADDRESS 为空 | 直接测节点 IP 和端口，以 HTTP 响应为准 |
| 超时或拒绝连接 | 检查路由、防火墙、监听端口和节点标签。LB 有 IP 仍超时时查 L2 租约、网卡和 ARP |
| HTTP 404 | 核对 Host、路径、`ingressClassName` 及控制器是否接管 |
| HTTP 503 | 检查后端 Pod Ready、EndpointSlice 是否有地址、Service 的 targetPort 和网络策略 |
| LB 一直 pending | 查看 Service 事件、控制器、地址池余量和 Service 标签是否匹配 |

```bash
k -n ingress-check describe ingress echo
k -n ingress-check get endpointslices -o wide
k -n kube-system describe svc cilium-ingress  # 仅 Service 模式
k -n kube-system logs deployment/cilium-operator --tail=80
```

仅清理本次新建的示例命名空间。若入口切换也只是实验，先用 `h history cilium` 确认没有他人的后续变更，按需执行 `h rollback cilium <切换前的修订号> --wait --timeout 10m`。恢复后确认无其他业务使用，再移除本次创建的专用地址池、策略或标签。Helm 回滚不会删除这些独立资源。

```bash
k delete namespace ingress-check
# 仅限本次新建且已不再使用的资源
# k delete ciliuml2announcementpolicy ingress-lan
# k delete ciliumloadbalancerippool ingress-vip
# k label node "$NODE" opskit-ingress-
```

参考 [Helm upgrade 参数](https://helm.sh/docs/helm/helm_upgrade/)、[Cilium Ingress](https://docs.cilium.io/en/stable/network/servicemesh/ingress/)、[1.20.5 Chart 参数](https://github.com/cilium/cilium/blob/v1.20.5/install/kubernetes/cilium/values.yaml)、[LB IPAM](https://docs.cilium.io/en/stable/network/lb-ipam/) 和 [L2 Announcements](https://docs.cilium.io/en/stable/network/l2-announcements/)。
