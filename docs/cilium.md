# Cilium 操作手册

**用 OpsKit 装过 Cilium？** 默认已开启 Ingress，所有业务共用一个 NodePort 入口。先确认集群，再[部署示例并验证](#三开启和验证-ingress)。只用 Ingress 无需开启 Gateway API。

| 需要什么 | 操作 |
|---|---|
| 新集群安装 | 任选 [OpsKit](#用-opskit-安装) 或 [Helm](#用-helm-部署-cilium) |
| 节点 IP + 高端口 | [NodePort](#nodeport)，无需外部 LB |
| VIP 或域名 + 80/443 | [LoadBalancer](#loadbalancer)，云 LB、MetalLB 或裸机 L2 |
| 节点直接监听 8080 | [hostNetwork](#hostnetwork)，只在选定节点开放 |

## 一、确认目标集群

在仓库根目录打开 Bash。只设置一次 `KUBECONFIG`，本终端后续的 kubectl 和 Helm 命令都会使用它。示例文件在 [docs/examples/cilium](examples/cilium/)。

```bash
export KUBECONFIG=./prod.kubeconfig
kubectl config current-context
kubectl get nodes -o wide
helm list -n kube-system --all --filter '^cilium$'
```

确认上下文正确。已有 `cilium` Release 时跳过首次安装。本文使用 Chart `1.20.5`，升级和启用功能时必须与已装版本一致。

<details>
<summary>还没有集群？用 kind 创建测试环境</summary>

先启动 Docker。若使用初始化模板，把 `kind.version` 改为本机 kind 版本。下方 `kind create --version` 指定 Kubernetes 版本。

```bash
opskit kind install --version v0.31.0
opskit kubectl install --version v1.35.0
export KUBECONFIG=./cilium-lab.kubeconfig
opskit kind create --name cilium-lab --version v1.35.0 --cni cilium --kubeconfig "$KUBECONFIG"
```

该模式跳过 kindnet、kube-proxy 和 Ingress NGINX。安装 Cilium 前节点可能为 NotReady。下文 API 地址 `10.0.0.10` 改为 `cilium-lab-control-plane`。

</details>

## 二、首次安装

OpsKit 支持 Cilium 1.20.x 和 Kubernetes 1.24 及以上。先确认集群没有其他 CNI 或 kube-proxy，每个节点已分配 Pod CIDR，且能直接访问 API Server。下面用 `10.0.0.10:6443` 举例，请换成实际地址。

```bash
kubectl get ds -A
kubectl get nodes -o custom-columns=NAME:.metadata.name,CIDR:.spec.podCIDR,CIDRS:.spec.podCIDRs
```

### 用 OpsKit 安装

```bash
opskit cilium install --kubeconfig "$KUBECONFIG" --api-host 10.0.0.10 --api-port 6443
```

加 `--dry-run` 预览。缺少 Helm 时先运行 `opskit helm install`。内网镜像可用 `--values ./cilium-values.yaml` 配置。OpsKit 用 `--set` 固定 NodePort，单改 values 无法切换入口。安装后直接[验证](#三开启和验证-ingress)。

### 用 Helm 部署 Cilium

以下安装和切换命令使用同一个 Chart 仓库。先添加一次，地址对应 `cilium.chart_repo`。自建 Nexus 时使用 Helm Proxy，上游为 `https://helm.cilium.io/`。

```bash
helm repo add opskit-cilium https://nexus.sxxpqp.top/repository/cilium-helm/
```

**已有 Release 只需添加仓库，然后跳到[选择入口](#三开启和验证-ingress)。** 新集群用 [base.yaml](examples/cilium/base.yaml) 启用 kube-proxy 替代、Kubernetes IPAM、Hubble Relay/UI 和 L7 代理，再加一份入口配置。

```bash
helm install cilium opskit-cilium/cilium -n kube-system --version 1.20.5 \
  -f docs/examples/cilium/base.yaml -f docs/examples/cilium/nodeport.yaml \
  --set-string k8sServiceHost=10.0.0.10 --set k8sServicePort=6443 --wait --timeout 10m
```

首次安装也可把第二个文件换成 [loadbalancer.yaml](examples/cilium/loadbalancer.yaml) 或 [hostnetwork.yaml](examples/cilium/hostnetwork.yaml)。裸机 L2 还需追加 `-f docs/examples/cilium/l2.yaml` 并去掉 `--wait`，等 CRD 建立后[创建 VIP](#裸机-l2)。hostNetwork 先按下文给节点打标签。

```bash
kubectl wait --for=condition=Ready nodes --all --timeout=10m
kubectl -n kube-system rollout status deployment/coredns --timeout=10m
```

## 三、开启和验证 Ingress

```bash
kubectl get ingressclass cilium
kubectl -n kube-system get svc cilium-ingress
```

控制器应为 `cilium.io/ingress-controller`。已有 Release 若未开启 Ingress，确认 `kubeProxyReplacement` 和 `l7Proxy` 都为 `true` 后执行以下命令。它会保留已有入口模式，旧版 `dedicated` 需要按下文切换为共享入口。

```bash
opskit cilium enable ingress --kubeconfig "$KUBECONFIG" --version 1.20.5
```

### 部署测试应用

确认 `ingress-check` 命名空间未被占用。以下命令创建[测试后端、Service 和 Ingress](examples/cilium/ingress-check.yaml)。请求头指定域名，无需修改 DNS。

```bash
kubectl create namespace ingress-check && \
  kubectl -n ingress-check apply -f docs/examples/cilium/ingress-check.yaml
kubectl -n ingress-check rollout status deployment/echo --timeout=2m
```

**通过标准**是 HTTP 200 且正文为 `opskit-ingress-ok`。下文的 IP 和端口都是示例，换成实际查询结果。切换模式会影响所有共享 Ingress。需要切换时先[添加 Helm 仓库](#用-helm-部署-cilium)，用 `helm history cilium -n kube-system` 记录修订号并安排维护窗口。只验证当前模式时跳过升级命令。

### NodePort

**OpsKit 默认入口，直接验证。** 假设节点 IP 是 `192.168.10.11`，Service 显示 `80:31234/TCP`，HTTP 请求使用 `31234`。

```bash
kubectl get nodes -o wide
kubectl -n kube-system get svc cilium-ingress
curl -i -H 'Host: demo.example.com' http://192.168.10.11:31234/
```

从其他模式切回时执行下方命令。要固定为 30080/30443，先确认端口可用，再取消 [nodeport.yaml](examples/cilium/nodeport.yaml) 中两行端口配置的注释。

```bash
helm upgrade cilium opskit-cilium/cilium -n kube-system --version 1.20.5 \
  --reuse-values -f docs/examples/cilium/nodeport.yaml --wait --timeout 10m
```

kind 节点是容器。Docker Desktop 宿主机无法直连容器 IP，或网桥网关作为源地址时连接被重置，可从临时 Pod 请求节点的 INTERNAL-IP。此检查只验证集群内部链路。

```bash
kubectl -n ingress-check run probe --rm -i --restart=Never --image=curlimages/curl:8.12.1 -- \
  -i -H 'Host: demo.example.com' http://172.18.0.2:31234/
```

### LoadBalancer

**已有云 LB 或 MetalLB** 时，确认有可分配地址后执行以下升级。没有 LB 的裸机集群直接走[裸机 L2](#裸机-l2)，两条路径选一条。

```bash
helm upgrade cilium opskit-cilium/cilium -n kube-system --version 1.20.5 \
  --reuse-values -f docs/examples/cilium/loadbalancer.yaml --wait --timeout 10m
```

#### 验证 LB

等 `EXTERNAL-IP` 显示实际 IP 或域名后，再从客户端请求。裸机 L2 请用同网段的另一台机器测试。

```bash
kubectl -n kube-system get svc cilium-ingress
curl -i -H 'Host: demo.example.com' http://192.168.10.240/
```

#### 裸机 L2

Cilium LB IPAM 分配 VIP，L2 Announcements 通过 ARP 通告地址。先把 [vip.yaml](examples/cilium/vip.yaml) 中的 `192.168.10.240/32` 改为节点同网段内已预留、未占用且不在 DHCP 动态范围的地址。跨网段访问还需要路由。

[第二份配置](examples/cilium/l2.yaml) 开启 L2 并给入口 Service 加标签。这里省略 `--wait`，避免 Helm 等待尚未分配的 VIP。若首次安装时已加载这两份配置，跳过升级，直接创建地址池和通告策略。

```bash
helm upgrade cilium opskit-cilium/cilium -n kube-system --version 1.20.5 --reuse-values \
  -f docs/examples/cilium/loadbalancer.yaml -f docs/examples/cilium/l2.yaml
```

```bash
kubectl get ciliumloadbalancerippools,ciliuml2announcementpolicies
kubectl apply -f docs/examples/cilium/vip.yaml
kubectl -n kube-system get leases | grep cilium-l2
```

完成后按[验证 LB](#验证-lb)测试。保持 `externalTrafficPolicy: Cluster`。避免地址池重叠或多个控制器管理同一 VIP。切换到云 LB 前核对旧标签和策略，`--reuse-values` 会保留未覆盖的设置。

### hostNetwork

[hostnetwork.yaml](examples/cilium/hostnetwork.yaml) 让 Envoy 直接监听带标签节点的 8080。先确认端口空闲和防火墙允许访问。把 `worker-01` 换成实际节点名。使用低于 1024 的端口需另配 `NET_BIND_SERVICE`。

```bash
kubectl label node worker-01 opskit-ingress=edge
```

已有集群再执行升级。

```bash
helm upgrade cilium opskit-cilium/cilium -n kube-system --version 1.20.5 \
  --reuse-values -f docs/examples/cilium/hostnetwork.yaml --wait --timeout 10m
```

[Chart 1.20.5](https://github.com/cilium/cilium/blob/v1.20.5/install/kubernetes/cilium/templates/cilium-ingress-service.yaml) 此时保留 ClusterIP Service，外部请求直接访问带标签节点。kind 的节点端口不会自动映射到宿主机。

```bash
kubectl get nodes -l opskit-ingress=edge -o wide
curl -i -H 'Host: demo.example.com' http://192.168.10.11:8080/
```

### 排查与清理

切换入口后，先检查控制器和代理是否就绪。若配置已更新但 Pod 没有重新加载，在维护窗口按 [Cilium Ingress 指南](https://docs.cilium.io/en/stable/network/servicemesh/ingress/) 滚动重启 operator 和 agent。

```bash
kubectl -n kube-system rollout status deployment/cilium-operator
kubectl -n kube-system rollout status ds/cilium
kubectl -n kube-system rollout status ds/cilium-envoy
```

| 现象 | 先检查 |
|---|---|
| NodePort 模式 Ingress 的 ADDRESS 为空 | 直接测节点 IP 和端口，以 HTTP 响应为准 |
| 超时或拒绝连接 | 检查路由、防火墙、监听端口和节点标签。LB 有 IP 仍超时时查 L2 租约、网卡和 ARP |
| HTTP 404 | 核对 Host、路径、`ingressClassName` 及控制器是否接管 |
| HTTP 503 | 检查后端 Pod Ready、EndpointSlice 是否有地址、Service 的 targetPort 和网络策略 |
| LB 一直 pending | 查看 Service 事件、控制器、地址池余量和 Service 标签是否匹配 |

```bash
kubectl -n ingress-check describe ingress echo
kubectl -n ingress-check get endpointslices -o wide
kubectl -n kube-system describe svc cilium-ingress  # 仅 Service 模式
kubectl -n kube-system logs deployment/cilium-operator --tail=80
```

只删除本次专门创建的测试命名空间。

```bash
kubectl delete namespace ingress-check
```

需要回滚时先核对 `helm history cilium -n kube-system`，再执行 `helm rollback cilium 修订号 -n kube-system --wait --timeout 10m`。回滚不会移除独立资源。确认没有其他业务使用后，按需运行 `kubectl delete -f docs/examples/cilium/vip.yaml` 或 `kubectl label node worker-01 opskit-ingress-`。

## 可选：Gateway API

已启用 kube-proxy 替代和 L7 代理时，用同版本 Chart 开启 Gateway API。OpsKit 从 `cilium.gateway_crds_url` 获取清单，先建立 CRD，再应用集群支持的其他对象。Kubernetes 1.26 以下由 OpsKit 单独创建 GatewayClass，跳过不支持的校验策略。

```bash
opskit cilium enable gateway --kubeconfig "$KUBECONFIG" --version 1.20.5
kubectl get gatewayclass
kubectl get gateway,httproute -A
```

业务需自行创建 Gateway 和 HTTPRoute。每个 Gateway 生成独立的 `cilium-gateway-名称` LoadBalancer Service。上面的 `vip.yaml` 只匹配带专用标签的 Ingress Service。Gateway 需另配 LB 地址，检查 Gateway 的 `Programmed` 和 HTTPRoute 的 `Accepted`、`ResolvedRefs` 都为 True，再请求业务地址。

<details>
<summary>kind 实验集群的 Gateway 地址池</summary>

在专用实验集群中选择 Docker 网桥网段内的空闲 IP，替换下方示例。该地址池未限定 Service，确保没有其他待分配的 LB。分配地址后仍需验证客户端网络可达性。

```bash
kubectl apply -f - <<'EOF'
apiVersion: cilium.io/v2
kind: CiliumLoadBalancerIPPool
metadata:
  name: kind-pool
spec:
  blocks:
  - cidr: "172.18.0.101/32"
EOF
```

</details>

参考 [Helm upgrade 参数](https://helm.sh/docs/helm/helm_upgrade/)、[Cilium Ingress](https://docs.cilium.io/en/stable/network/servicemesh/ingress/)、[1.20.5 Chart 参数](https://github.com/cilium/cilium/blob/v1.20.5/install/kubernetes/cilium/values.yaml)、[LB IPAM](https://docs.cilium.io/en/stable/network/lb-ipam/) 和 [L2 Announcements](https://docs.cilium.io/en/stable/network/l2-announcements/)。
