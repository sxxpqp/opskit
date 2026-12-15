# Cilium 操作手册

Cilium 负责 Kubernetes 集群里应用之间的网络通信。装好 Cilium 后，还可以让集群外的人用网址访问应用。本文先用 Ingress 做一次 HTTP 测试，**看到 `200 OK` 和 `opskit-ingress-ok` 就算成功**。全程不需要购买域名。

| 你现在的情况 | 从哪里开始 |
|---|---|
| 还没有集群，想在电脑上试一试 | 用 Docker [创建 kind 测试集群](#一确认目标集群)，再用 OpsKit 安装 |
| 有新集群，尚未安装网络插件 | [检查安装条件](#二首次安装)，OpsKit 和 Helm 选一种 |
| 已装 Cilium，Ingress 没开启 | [用 Helm 开启 Ingress](#用-helm-开启-ingress) |
| 已用 OpsKit 安装 Cilium | [确认目标集群](#一确认目标集群)后，直接[验证 Ingress](#三开启和验证-ingress) |
| 已有 Ingress，想换访问地址 | [NodePort](#nodeport) · [LoadBalancer](#loadbalancer) · [hostNetwork](#hostnetwork) |
| 想用 Gateway 和 HTTPRoute 转发请求 | 直接看 [Gateway API](#gateway-api)，可跳过 Ingress 测试 |

## 一、确认目标集群

在仓库根目录打开 Bash，也就是能看到 `README.md` 和 `docs` 的目录。Windows 可用 Git Bash。下文的命令在同一个终端执行。

准备好 `kubectl`（操作集群）、`helm`（安装和更新组件）和 `curl`（发送测试请求）。用 OpsKit 安装时还需要 `opskit`。如果已有 OpsKit 但缺少 Helm，先运行 `opskit helm install`。

**已有集群**，把下面的路径换成管理员提供的连接文件。`KUBECONFIG` 告诉后续命令要访问哪个集群。没有集群则跳过这条命令，展开下方示例。

```bash
export KUBECONFIG=./prod.kubeconfig
```

<details>
<summary>没有集群？用 kind 在本机 Docker 中创建一个</summary>

先启动 Docker。下面创建名为 `cilium-lab` 的测试集群。已装好 kind 和 kubectl 时跳过前两条命令。

```bash
opskit kind install --version v0.31.0
opskit kubectl install --version v1.35.0
export KUBECONFIG=./cilium-lab.kubeconfig
opskit kind create --name cilium-lab --version v1.35.0 --cni cilium --kubeconfig "$KUBECONFIG"
```

`--cni cilium` 为后续安装留出位置，跳过 kindnet、kube-proxy 和 Ingress NGINX。此时 Cilium 还没装，节点暂时显示 `NotReady` 是正常的。

若用过 `opskit config init`，把配置中的 `kind.version` 调整为本机 kind 版本（这里是 `v0.31.0`）。`kind create --version` 指定的是集群的 Kubernetes 版本（这里是 `v1.35.0`）。

</details>

**确认连对了集群**，再运行任何安装或升级命令。

```bash
kubectl config current-context
kubectl get nodes -o wide
helm list -n kube-system --all --filter '^cilium$'
```

- 第一条显示当前连接名称，第二条列出节点。名称或节点不符合预期时，停下来检查 `KUBECONFIG`。
- 最后一条列出 Helm 管理的 Cilium 安装记录（Release）。若 `STATUS` 为 `deployed`，跳过首次安装。`CHART` 显示 `cilium-1.20.5` 时，后续命令填 `--version 1.20.5`。已装其他版本时要与实际版本一致。
- 只有表头时，继续下面的检查。若状态是 `failed` 或 `pending-upgrade`，先用 `helm status cilium -n kube-system` 查看原因，不要重复安装。

## 二、首次安装

OpsKit 的安装入口支持 Kubernetes 1.24 及以上和 Cilium 1.20.x。**只在尚未安装网络插件的新集群执行本节**。先看集群里已经运行了什么。

```bash
kubectl get daemonsets -A
kubectl get nodes -o custom-columns=NAME:.metadata.name,CIDR:.spec.podCIDR,CIDRS:.spec.podCIDRs
```

1. 如果出现 `kube-proxy`、`calico-node`、`kube-flannel`、`kindnet` 或 `cilium`，先停止。已有网络插件（CNI）的集群需要单独规划迁移，直接替换可能中断网络。
2. 每个节点都要有分给应用的 IP 网段（Pod CIDR），例如 `10.244.0.0/24`。同一行的 `CIDR` 和 `CIDRS` 都为空时，先解决网段分配问题。
3. 准备好所有节点都能直连的 Kubernetes 管理接口（API Server）地址。下表中的主机和端口要分开填，主机不带 `https://`。

| 环境 | 主机 | 端口 |
|---|---|---|
| 本文的 kind 集群 | `cilium-lab-control-plane` | `6443` |
| 自建集群 | 示例 `10.0.0.10`，换成实际控制平面地址或域名 | 示例 `6443`，按实际端口填写 |

**下面两种安装方式只选一种。** 两种示例都使用共享 NodePort，安装结束后走同一套检查。

### 用 OpsKit 安装

先预览。kind 用户把下面两条命令中的 `10.0.0.10` 都换成 `cilium-lab-control-plane`。

```bash
opskit cilium install --kubeconfig "$KUBECONFIG" --api-host 10.0.0.10 --api-port 6443 --dry-run
```

检查输出的主机、端口和安装包版本。预览不连接集群。确认无误后再执行安装。

```bash
opskit cilium install --kubeconfig "$KUBECONFIG" --api-host 10.0.0.10 --api-port 6443
```

成功后直接[检查安装结果](#检查安装结果)。如果需要内部镜像仓库，可加 `--values ./cilium-values.yaml` 指定本地配置文件。OpsKit 固定以 NodePort 安装，要换入口请按第三节操作。

### 用 Helm 部署 Cilium

**第一步，确认 Nexus 能提供安装包。** 下面的命令只查询 Chart（Helm 安装包），不会修改集群。看到 `name: cilium` 和 `version: 1.20.5` 再继续。

```bash
helm show chart cilium --repo https://nexus.sxxpqp.top/repository/cilium-helm/ --version 1.20.5
```

**已经安装过 Cilium 的用户到此即可返回原步骤。** 安装、升级、开启 Ingress 和 Gateway API 都直接传 `--repo`，不需要 `helm repo add` 或本地仓库别名。

<details>
<summary>OpsKit 和手动部署分别从哪里下载？如何换成自己的 Nexus 或官方源？</summary>

OpsKit 使用[配置模板](../config.example.yaml)中的默认地址。手动运行 Helm 和 kubectl 时，它们不会读取 `opskit.yaml`，请把示例里的地址换成自己的实际配置。

| 下载内容 | OpsKit 配置项 | 手动命令 | Nexus 代理仓库及上游 |
|---|---|---|---|
| Cilium 安装包 | `cilium.chart_repo`，可用 `--chart-repo` 覆盖 | `helm ... --repo` 后填仓库根地址 | `cilium-helm`，Helm proxy，代理 `https://helm.cilium.io/` |
| Gateway API 标准清单 | `cilium.gateway_crds_url`，可用 `--gateway-crds-url` 覆盖 | `kubectl apply --server-side -f` 后填文件完整地址 | `raw-github`，Raw proxy，代理 `https://github.com/` |

如果直接用官方源，Chart 仓库地址换成 `https://helm.cilium.io/`，Gateway API 清单换成 [GitHub 的 v1.6.3 标准清单](https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.6.3/standard-install.yaml)。两个地址独立配置。Nexus 是代理缓存，首次请求可能回源。节点拉取 Cilium、Envoy 和 Hubble 容器镜像还需要可用的镜像仓库。

</details>

**第二步，仅新集群执行安装。** [base.yaml](examples/cilium/base.yaml) 配置集群网络，[nodeport.yaml](examples/cilium/nodeport.yaml) 开启 Ingress 并让节点提供访问端口。把 `k8sServiceHost` 和 `k8sServicePort` 换成上表中的实际值。

```bash
helm install cilium cilium --repo https://nexus.sxxpqp.top/repository/cilium-helm/ \
  -n kube-system --version 1.20.5 \
  -f docs/examples/cilium/base.yaml -f docs/examples/cilium/nodeport.yaml \
  --set-string k8sServiceHost=10.0.0.10 --set k8sServicePort=6443 --wait --timeout 10m
```

<details>
<summary>首次安装就要用 LoadBalancer 或 hostNetwork，怎么改？</summary>

保留 `base.yaml`。它让 Cilium 接管 kube-proxy 的工作，按节点网段分配 Pod IP，并开启 Hubble 流量观察和处理 HTTP 请求的代理。只改入口配置。

- 已有云负载均衡或 MetalLB：把 `nodeport.yaml` 换成 [loadbalancer.yaml](examples/cilium/loadbalancer.yaml)。
- 裸机自建负载均衡：按上一条换文件，再追加 `-f docs/examples/cilium/l2.yaml` 并去掉 `--wait`。等网络组件就绪后[创建地址池](#裸机-l2)。
- 节点直接监听：先按 [hostNetwork](#hostnetwork) 给节点打标签，再把 `nodeport.yaml` 换成 [hostnetwork.yaml](examples/cilium/hostnetwork.yaml)。

</details>

### 检查安装结果

```bash
kubectl wait --for=condition=Ready nodes --all --timeout=10m
kubectl -n kube-system rollout status deployment/coredns --timeout=10m
kubectl -n kube-system get pods
```

节点应显示 `condition met`，集群的域名解析服务 CoreDNS 应显示 `successfully rolled out`。检查 `cilium`、`cilium-operator` 和 `cilium-envoy` 的 Pod 是否为 `Running`，且 `READY` 两侧数字相同，例如 `1/1`。如果出现 `ImagePullBackOff`，先检查节点能否拉取镜像。

## 三、开启和验证 Ingress

**目标是让请求到达测试应用。** Ingress 是一条转发规则。下面的示例让 Cilium 收到发往 `demo.example.com/` 的请求后，转给名为 `echo` 的服务（Service），再由实际运行应用的 Pod 返回 `opskit-ingress-ok`。

### 检查 Ingress 是否开启

先按[第一节](#一确认目标集群)选好集群。用 OpsKit 新装的集群默认已经开启 Ingress。

```bash
kubectl get ingressclass cilium
kubectl -n kube-system get svc cilium-ingress
```

若提示 `NotFound`，先看[用 Helm 开启 Ingress](#用-helm-开启-ingress)。第一条的 `CONTROLLER` 应为 `cilium.io/ingress-controller`，表示由 Cilium 处理规则。再看第二条的 `TYPE` 列，记下当前入口类型。

| TYPE | 请求发给谁 | 下一步 |
|---|---|---|
| `NodePort` | 节点 IP 和分配的端口 | [查看端口并测试](#nodeport) |
| `LoadBalancer` | 负载均衡器分配的 IP 或域名 | [查看外部地址并测试](#验证-lb) |
| `ClusterIP` | 本文的 hostNetwork 模式直接访问指定节点 | [确认节点和监听端口](#hostnetwork) |

### 用 Helm 开启 Ingress

**已安装 Cilium，但没有开启 Ingress**，执行下面的升级即可。无需卸载或重新安装。只查不到 `cilium-ingress` Service 时，先检查配置。`dedicated` 模式会给每条 Ingress 单独分配入口，也可能没有这个共享 Service。

**1. 查版本和开关。** 先按[第一节](#一确认目标集群)确认目标集群。

```bash
helm list -n kube-system --filter '^cilium$'
helm get values cilium -n kube-system --all -o yaml | grep -E '^(kubeProxyReplacement|l7Proxy):'
helm get values cilium -n kube-system --all -o yaml | grep -A 15 '^ingressController:'
```

- `CHART` 显示 `cilium-1.20.5`，下文就填 `--version 1.20.5`。其他版本请换成已安装的版本。
- [Cilium Ingress 要求](https://docs.cilium.io/en/stable/network/servicemesh/ingress/) `kubeProxyReplacement` 和 `l7Proxy` 都为 `true`。任一项关闭时先检查现有网络方案，不要直接替换正在工作的 kube-proxy。
- 看 `ingressController` 下**第一层**的 `enabled`。如果已经是 `true`，直接[部署测试应用](#部署测试应用)。若为 `false`，继续下一步。

**2. 核对下载地址。** 用过 OpsKit 时，可先预览它实际传给 Helm 的参数。没有 OpsKit 时直接执行第二条，确认 Nexus 可提供已装版本。

```bash
opskit cilium enable ingress --kubeconfig "$KUBECONFIG" --version 1.20.5 --dry-run
helm show chart cilium --repo https://nexus.sxxpqp.top/repository/cilium-helm/ --version 1.20.5
```

若预览中的 `--repo` 与示例不同，请使用预览中的实际地址。下方 `helm upgrade cilium cilium` 中，第一个 `cilium` 是集群里的安装名称，第二个是仓库里的 Chart 名称。

**3. 两种方式只选一种。** `--reuse-values` 保留未覆盖的配置。命令会滚动更新 Cilium 组件，生产集群请安排维护窗口。

**方式 A：只开启 Ingress，保留原入口方式。** 它与 `opskit cilium enable ingress` 传给 Helm 的开关一致。

```bash
helm upgrade cilium cilium --repo https://nexus.sxxpqp.top/repository/cilium-helm/ \
  -n kube-system --version 1.20.5 \
  --reuse-values --set ingressController.enabled=true \
  --set rollOutCiliumPods=true,operator.rollOutPods=true --wait --timeout 10m
```

**方式 B：开启 Ingress，使用节点 IP 和端口访问。** 没有负载均衡器时可选这种方式。所有使用共享模式的路由都会经过 `cilium-ingress`。

```bash
helm upgrade cilium cilium --repo https://nexus.sxxpqp.top/repository/cilium-helm/ \
  -n kube-system --version 1.20.5 \
  --reuse-values --set ingressController.enabled=true \
  --set ingressController.loadbalancerMode=shared,ingressController.service.type=NodePort \
  --set ingressController.hostNetwork.enabled=false \
  --set rollOutCiliumPods=true,operator.rollOutPods=true --wait --timeout 10m
```

**4. 确认开启成功。**

```bash
kubectl -n kube-system rollout status deployment/cilium-operator --timeout=5m
kubectl -n kube-system rollout status ds/cilium --timeout=5m
kubectl get ingressclass cilium
```

`CONTROLLER` 应显示 `cilium.io/ingress-controller`。如果选了方式 B，再查看共享入口的端口。

```bash
kubectl -n kube-system get svc cilium-ingress
```

示例输出如下，实际端口由集群分配。

```text
NAME             TYPE       CLUSTER-IP     EXTERNAL-IP   PORT(S)                      AGE
cilium-ingress   NodePort   10.96.12.34    <none>        80:31234/TCP,443:32443/TCP   1m
```

这里的 HTTP 端口是 `31234`，HTTPS 端口是 `32443`。NodePort 模式下 `EXTERNAL-IP` 为 `<none>` 很正常。接下来[部署测试应用](#部署测试应用)，再用[节点 IP 和 HTTP 端口](#nodeport)验证请求。

<details>
<summary>已安装 OpsKit？也可以用这一条命令代替上面的第一种 Helm 升级。</summary>

```bash
opskit cilium enable ingress --kubeconfig "$KUBECONFIG" --version 1.20.5
```

该命令只开启控制器，保留已有入口模式。执行后按第 4 步验证。

</details>

### 部署测试应用

[ingress-check.yaml](examples/cilium/ingress-check.yaml) 包含测试应用、Service 和 Ingress。先创建独立的测试空间，避免与业务资源混用。如果提示 `AlreadyExists`，先停下来确认这个空间归谁使用。

```bash
kubectl create namespace ingress-check
```

```bash
kubectl -n ingress-check apply -f docs/examples/cilium/ingress-check.yaml
kubectl -n ingress-check rollout status deployment/echo --timeout=2m
kubectl -n ingress-check get pods,svc,ingress
```

确认 Pod 显示 `1/1 Running`，Service 名为 `echo`，Ingress 的 `HOSTS` 为 `demo.example.com`。接下来**只测当前入口**。下面的 `curl` 命令只替换 IP 和端口，保留 `Host: demo.example.com`，这样无需配置域名解析。

所有入口都用同一个成功标准。响应的第一行和正文应类似下面的示例，中间的响应头已省略。

```text
HTTP/1.1 200 OK

opskit-ingress-ok
```

<details>
<summary>要切换入口？先做这两项准备。只验证时跳过。</summary>

1. 先[核对 Nexus 地址和版本](#用-helm-部署-cilium)。用 `helm history cilium -n kube-system` 记下当前 `REVISION`（修订号）和 `CHART`（安装包版本）。
2. 以下 `helm upgrade` 更新现有安装，`--reuse-values` 保留未覆盖的配置。切换会影响所有共享入口，可能改变 IP 和端口。先安排维护窗口，按实际版本替换 `1.20.5`。升级完成后重新查询地址。

</details>

### NodePort

这是 OpsKit 默认入口。先查节点 IP 和端口，**无需升级**。

```bash
kubectl get nodes -o wide
kubectl -n kube-system get svc cilium-ingress
```

假设第一条的 `INTERNAL-IP` 为 `192.168.10.11`，第二条的 `PORT(S)` 为 `80:31234/TCP,443:32443/TCP`。我们测 HTTP，找到 `80:` 后面的 **31234**。`443:` 对应 HTTPS，本例不使用。

```bash
curl -i -H 'Host: demo.example.com' http://192.168.10.11:31234/
```

<details>
<summary>如何切回 NodePort 或固定端口？</summary>

默认自动分配端口。要固定为 30080 和 30443，先确认端口可用且在集群允许范围内，再取消 [nodeport.yaml](examples/cilium/nodeport.yaml) 中两行端口配置的注释。

```bash
helm upgrade cilium cilium --repo https://nexus.sxxpqp.top/repository/cilium-helm/ \
  -n kube-system --version 1.20.5 \
  --reuse-values -f docs/examples/cilium/nodeport.yaml --wait --timeout 10m
```

重新查询 `PORT(S)`。若显示 `80:30080/TCP`，把上面请求中的 `31234` 换成 `30080`。

</details>

<details>
<summary>kind 测试时，电脑访问不了节点 IP？</summary>

kind 节点是 Docker 容器。Docker Desktop 有时无法从电脑直接访问容器 IP。可临时启动一个 Pod，在集群内发起请求。请将示例地址换成实际节点的 `INTERNAL-IP` 和 HTTP 端口。

```bash
kubectl -n ingress-check run probe --rm -i --restart=Never --image=curlimages/curl:8.12.1 -- \
  -i -H 'Host: demo.example.com' http://172.18.0.2:31234/
```

这里返回成功说明集群内的转发正常。从电脑或其他外部客户端访问还需要网络能到达该节点。

</details>

### LoadBalancer

希望用户访问一个固定地址、不用记节点端口时，可以用负载均衡器（LB）。**已经有外部地址就直接[验证 LB](#验证-lb)**。需要新建时，下面两种方式只选一种。

- 集群已经有云负载均衡服务或 MetalLB，确认有空闲地址后，执行下面的升级命令，再验证。
- 自建服务器没有负载均衡器，且客户端和节点在同一局域网，跳到[裸机 L2](#裸机-l2)。

```bash
helm upgrade cilium cilium --repo https://nexus.sxxpqp.top/repository/cilium-helm/ \
  -n kube-system --version 1.20.5 \
  --reuse-values -f docs/examples/cilium/loadbalancer.yaml --wait --timeout 10m
```

#### 验证 LB

```bash
kubectl -n kube-system get svc cilium-ingress
```

看 `EXTERNAL-IP` 列。`<pending>` 表示尚未分配地址。拿到 IP 或域名后，用它替换下面的 `192.168.10.240`。HTTP 默认走 80 端口。裸机 L2 请从同网段的另一台机器测试。

```bash
curl -i -H 'Host: demo.example.com' http://192.168.10.240/
```

#### 裸机 L2

这里让 Cilium 完成两件事。LB IPAM 给入口分配一个虚拟 IP（VIP），L2 Announcements 让同一局域网里的其他机器知道该把请求发给哪个节点。只有 IP，没有通告或路由，外部机器仍可能访问不到。

**第一步，预留地址。** 请网络管理员确认一个节点同网段、未被占用、不会被 DHCP 自动分配的 IP。将 [vip.yaml](examples/cilium/vip.yaml) 的 `192.168.10.240/32` 换成该地址，保留表示单个 IP 的 `/32`。先检查现有地址池，避免重叠。

```bash
kubectl get ciliumloadbalancerippools,ciliuml2announcementpolicies
```

**第二步，切换入口并开启通告。** [loadbalancer.yaml](examples/cilium/loadbalancer.yaml) 设置入口类型，[l2.yaml](examples/cilium/l2.yaml) 开启通告并给入口打上 `opskit-ingress=public` 标签。首次安装已加载两份文件时直接做第三步。这里省略 `--wait`，避免 Helm 一直等待下一步才分配的 IP。

```bash
helm upgrade cilium cilium --repo https://nexus.sxxpqp.top/repository/cilium-helm/ \
  -n kube-system --version 1.20.5 --reuse-values \
  -f docs/examples/cilium/loadbalancer.yaml -f docs/examples/cilium/l2.yaml
```

**第三步，创建地址池和通告策略。** 两者只选择带上述标签的服务。

```bash
kubectl apply -f docs/examples/cilium/vip.yaml
kubectl -n kube-system get svc cilium-ingress
kubectl -n kube-system get leases | grep cilium-l2
```

`EXTERNAL-IP` 应显示预留的地址，最后一条应能查到负责通告的节点租约。接下来[验证 LB](#验证-lb)。保持 `externalTrafficPolicy: Cluster`。以后若改用云 LB，先确认旧标签和策略不会继续管理同一地址。

### hostNetwork

适合让指定节点直接接收 HTTP 请求。本文让 Cilium 的 HTTP 代理 Envoy 在标记过的节点监听 8080。先用 `kubectl get nodes -o wide` 查节点名，确认目标节点的 8080 端口空闲且允许客户端访问。

**选择节点。** 将 `worker-01` 换成实际节点名。下方标签决定哪些节点开放入口。

```bash
kubectl label node worker-01 opskit-ingress=edge
kubectl get nodes -l opskit-ingress=edge -o wide
```

**切换模式。** 如果正在准备首次安装，打完标签后返回[Helm 安装步骤](#用-helm-部署-cilium)，使用 [hostnetwork.yaml](examples/cilium/hostnetwork.yaml)。已有集群需要切换时执行下面的升级。

```bash
helm upgrade cilium cilium --repo https://nexus.sxxpqp.top/repository/cilium-helm/ \
  -n kube-system --version 1.20.5 \
  --reuse-values -f docs/examples/cilium/hostnetwork.yaml --wait --timeout 10m
```

**验证。** 使用带标签节点的 `INTERNAL-IP`。假设是 `192.168.10.11`，访问地址如下。

```bash
curl -i -H 'Host: demo.example.com' http://192.168.10.11:8080/
```

[Chart 1.20.5](https://github.com/cilium/cilium/blob/v1.20.5/install/kubernetes/cilium/templates/cilium-ingress-service.yaml) 在此模式下保留 ClusterIP Service，外部请求直接访问节点。kind 的 8080 不会自动映射到电脑的同名端口。若改用低于 1024 的端口，还需配置 `NET_BIND_SERVICE` 权限。

### 请求失败时怎么查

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

### 删除测试应用

确认 `ingress-check` 是本次新建的测试空间，里面没有其他业务。下面的命令会删除该空间内的所有资源。集群中的 Cilium 和入口配置会保留。

```bash
kubectl delete namespace ingress-check
```

<details>
<summary>切换入口后，怎么恢复之前的配置？</summary>

需要回滚时先核对 `helm history cilium -n kube-system`，再执行 `helm rollback cilium 修订号 -n kube-system --wait --timeout 10m`。回滚不会移除独立资源。确认没有其他业务使用后，按需运行 `kubectl delete -f docs/examples/cilium/vip.yaml` 或 `kubectl label node worker-01 opskit-ingress-`。

</details>

## Gateway API

**目标：访问一个测试网址，看到 `opskit-gateway-ok`。** 需要已安装 Cilium 的 Kubernetes 集群。可以直接从这里开始，不用先做 Ingress 测试，也不用购买域名。

假设你要把 `gw.example.com` 的访问请求交给一个名为 `echo` 的应用。下面四个名字会出现在命令输出中。

| 名称 | 在这个例子里做什么 |
|---|---|
| GatewayClass `cilium` | 指定由 Cilium 管理网关 |
| Gateway `demo` | 在 80 端口接收 HTTP 请求 |
| HTTPRoute `echo` | 把访问 `gw.example.com/` 的请求交给 `echo` 服务 |
| Service `echo` | 将请求转发到运行测试应用的 Pod，应用返回 `opskit-gateway-ok` |

**怎么选安装方式？** 装了 OpsKit 就用[自动安装](#用-opskit-启用)。没有 OpsKit 就用[手动安装](#用-kubectl-和-helm-手动安装)。两种方式只选一种。开启功能后还要[部署测试路由](#部署测试路由)，这一步才会生成可访问的入口。

### 安装前检查

在能看到 `docs` 目录的 Bash 终端执行。请把第一行的 `./prod.kubeconfig` 换成你的集群连接文件。kind 用户可改为 `export KUBECONFIG=./cilium-lab.kubeconfig`。

```bash
export KUBECONFIG=./prod.kubeconfig
kubectl config current-context
kubectl version
helm list -n kube-system --filter '^cilium$'
helm get values cilium -n kube-system --all -o yaml | grep -E '^(kubeProxyReplacement|l7Proxy):'
kubectl get crd | grep gateway.networking.k8s.io
```

读完输出再继续。

- `kubectl config current-context` 显示当前连接配置的名称。若目标不对，先换连接文件。
- 在 Helm 输出中找 `cilium` 这一行。状态应为 `deployed`。看到 `cilium-1.20.5`，下文就填 `--version 1.20.5`。这个版本号指 Cilium 安装包，和 Gateway API 的 `v1.6.3` 分开。
- `kubeProxyReplacement` 和 `l7Proxy` 都应为 `true`。没有安装 Cilium 时先按[首次安装](#二首次安装)操作。已有集群若开关关闭，先让集群管理员确认网络配置。
- 最后一条查的是 CRD，也就是 Kubernetes 能识别的资源类型。首次安装时没有输出很正常。已有结果时先确认由谁维护，避免覆盖其他网关共用的版本。

### 用 OpsKit 启用

先预览。此时不会连接或修改集群。

```bash
opskit cilium enable gateway --kubeconfig "$KUBECONFIG" --version 1.20.5 --dry-run
```

确认输出中的清单地址和版本正确，再执行下一条。它会更新集群网络组件，生产环境请安排维护窗口。成功后直接[检查控制器](#检查控制器)。

```bash
opskit cilium enable gateway --kubeconfig "$KUBECONFIG" --version 1.20.5
```

<details>
<summary>想了解 OpsKit 自动做了什么，或需要换下载地址？</summary>

1. 检查目标 context、Kubernetes 版本、Helm Release 和上述两个开关。
2. 从 `cilium.gateway_crds_url` 下载并缓存标准清单。先用 kubectl 服务端应用 CRD，等待全部 `Established`，再逐个应用其余对象。仅在集群不提供相应资源类型时跳过该对象。
3. 用 `helm upgrade --reuse-values` 保留 Ingress、API Server 和 IPAM 配置，开启 `gatewayAPI.enabled`，滚动更新 Cilium agent 和 operator。
4. Kubernetes 1.24、1.25 由 OpsKit 关闭 Chart 的 GatewayClass 创建开关，再在缺失时补建 `cilium` 类。其他版本若报准入策略类型错误，参见[兼容处理](#兼容处理)。

自建仓库可通过 `--config ./opskit.yaml` 读取 [YAML 配置](configuration.md#cilium-安装)，也可用 `--gateway-crds-url` 和 `--chart-repo` 分别覆盖清单与 Chart 地址。

</details>

### 用 kubectl 和 Helm 手动安装

<details>
<summary>没有 OpsKit？展开查看手动安装的两个步骤</summary>

kubectl 让 Kubernetes 识别 Gateway 和 HTTPRoute，Helm 负责打开 Cilium 中处理这些规则的程序。用过上面的自动安装命令且已成功时，跳过这里。

**第一步，用 kubectl 安装标准 CRD。** 如果只需要安装 Gateway API 的资源定义，到这一步即可。要让 Cilium 接收流量，还需开启控制器。

```bash
kubectl api-resources --api-group=admissionregistration.k8s.io
```

确认 `validatingadmissionpolicies` 和 `validatingadmissionpolicybindings` 都提供 `admissionregistration.k8s.io/v1`。如果缺少任一项，直接走[兼容处理](#兼容处理)。支持时执行下列命令，离线环境可把 URL 换成本地的同版 `standard-install.yaml`。

```bash
kubectl apply --server-side -f https://nexus.sxxpqp.top/repository/raw-github/kubernetes-sigs/gateway-api/releases/download/v1.6.3/standard-install.yaml
kubectl wait --for=condition=Established --timeout=2m \
  crd/gatewayclasses.gateway.networking.k8s.io \
  crd/gateways.gateway.networking.k8s.io \
  crd/httproutes.gateway.networking.k8s.io
kubectl api-resources --api-group=gateway.networking.k8s.io
```

标准清单还含准入策略和绑定。上面单独等待 HTTP 示例用到的三个 CRD，不能对整份清单等待 `Established`。

**第二步，用 Helm 开启 Cilium 控制器。** 先[核对 Nexus 地址和版本](#用-helm-部署-cilium)。以下参数与 OpsKit 的升级参数一致。已经开启并且 `cilium` 类已被接管的集群可跳过升级。

```bash
helm upgrade cilium cilium --repo https://nexus.sxxpqp.top/repository/cilium-helm/ \
  -n kube-system --version 1.20.5 \
  --reuse-values --set gatewayAPI.enabled=true \
  --set rollOutCiliumPods=true,operator.rollOutPods=true --wait --timeout 10m
```

完成后直接[检查控制器](#检查控制器)。

</details>

### 兼容处理

<details>
<summary>旧集群缺少 ValidatingAdmissionPolicy v1，或出现 no matches for kind 时展开</summary>

仅在集群不支持上述准入策略时使用。若 OpsKit 已装好 CRD，跳过下载和应用步骤。OpsKit 会按资源类型拆分清单，手动操作时可从同一 Nexus 地址下载文件，仅保留 CRD。

以下筛选命令只适用于这里的 **v1.6.3 标准清单**，其中 10 个 CRD 排在前面，两个准入对象排在末尾。先在空目录执行，避免覆盖同名文件。

```bash
curl -fsSL https://nexus.sxxpqp.top/repository/raw-github/kubernetes-sigs/gateway-api/releases/download/v1.6.3/standard-install.yaml -o standard-install.yaml
sed '/^apiVersion: admissionregistration/,$d' standard-install.yaml > gateway-crds.yaml
grep '^kind:' gateway-crds.yaml | sort | uniq -c
```

确认只显示 `10 CustomResourceDefinition` 后再应用。若结果不同，请停止并检查清单版本。

```bash
kubectl apply --server-side -f gateway-crds.yaml
kubectl wait --for=condition=Established --timeout=2m -f gateway-crds.yaml
```

Chart 1.20.5 的 GatewayClass 和准入策略受同一开关控制。先[核对 Nexus 地址和版本](#用-helm-部署-cilium)，确认 `helm history cilium -n kube-system` 中没有进行中的升级，再关闭这两个模板，单独创建 [GatewayClass](examples/cilium/gatewayclass.yaml)。

```bash
helm upgrade cilium cilium --repo https://nexus.sxxpqp.top/repository/cilium-helm/ \
  -n kube-system --version 1.20.5 \
  --reuse-values --set gatewayAPI.enabled=true,gatewayAPI.gatewayClass.create=false \
  --set rollOutCiliumPods=true,operator.rollOutPods=true --wait --timeout 10m
```

升级成功后，检查这个集群是否已有名为 `cilium` 的网关类。

```bash
kubectl get gatewayclass cilium
```

仅当上一条返回 `NotFound` 时，才执行下面的创建命令。已有同名类时核对控制器，不能覆盖其他控制器管理的类。

```bash
kubectl apply --server-side -f docs/examples/cilium/gatewayclass.yaml
```

</details>

### 检查控制器

```bash
kubectl -n kube-system rollout status deployment/cilium-operator --timeout=5m
kubectl -n kube-system rollout status ds/cilium --timeout=5m
kubectl get gatewayclass cilium
kubectl wait --for=condition=Accepted gatewayclass/cilium --timeout=2m
```

最后一条命令显示 `condition met` 就可以继续。上方表格应显示 `CONTROLLER` 为 `io.cilium/gateway-controller`，`ACCEPTED` 为 `True`。此时没有业务 Gateway 属正常情况。

### 部署测试路由

这一步会创建名为 `gateway-check` 的独立测试空间。若第一条命令提示 `AlreadyExists`，请停止，先确认这个空间里的资源归谁使用。[gateway-check.yaml](examples/cilium/gateway-check.yaml) 独立创建 echo 后端、Service、Gateway 和 HTTPRoute。

```bash
kubectl create namespace gateway-check && \
  kubectl -n gateway-check apply -f docs/examples/cilium/gateway-check.yaml
kubectl -n gateway-check rollout status deployment/echo --timeout=2m
kubectl -n gateway-check get gateway,httproute,svc
```

### 找到访问地址

看输出中 `service/cilium-gateway-demo` 这一行的 `EXTERNAL-IP` 列。它是网关给客户端使用的地址，也叫虚拟 IP（VIP），有些云平台显示域名。

- **已有地址或域名**：直接[验证请求](#验证请求)。
- **显示 `<pending>`**：还没有分配地址。云平台或安装了 MetalLB 的集群可以稍等片刻，再运行 `kubectl -n gateway-check get svc cilium-gateway-demo`。

<details>
<summary>kind 或裸机没有负载均衡器，如何分配一个测试地址？</summary>

网关会生成 `cilium-gateway-demo` LoadBalancer Service。它与 Ingress 的 `cilium-ingress` 分开，之前的 `vip.yaml` 只匹配 Ingress。

可用 [gateway-pool.yaml](examples/cilium/gateway-pool.yaml) 为这个测试 Service 单独分配 VIP。先把 `172.18.0.101/32` 换成实际网络里预留的空闲地址，避免与已有池重叠。kind 可用 `docker network inspect kind` 查看网段。

```bash
kubectl get ciliumloadbalancerippools
kubectl apply -f docs/examples/cilium/gateway-pool.yaml
kubectl -n gateway-check get svc cilium-gateway-demo
```

地址池只分配 IP。外部客户端还需要能到达 VIP 的路由或匹配该 Gateway Service 的 L2/BGP 通告。上文的 Ingress L2 策略不匹配此 Service。

</details>

### 验证请求

```bash
kubectl -n gateway-check wait --for=condition=Programmed gateway/demo --timeout=3m
kubectl -n gateway-check describe httproute echo
kubectl -n gateway-check get svc cilium-gateway-demo
```

检查 HTTPRoute 在父级 `demo` 下的 `Accepted` 和 `ResolvedRefs` 都为 `True`。假设上一步的地址是 `172.18.0.101`，执行下面的请求。**只替换 IP，保留 `Host: gw.example.com`**，网关靠它选择路由。

```bash
curl -i -H 'Host: gw.example.com' http://172.18.0.101/
```

成功时第一行包含 `200 OK`，最后一行是 `opskit-gateway-ok`。只有两项都符合，才确认访问到了测试应用。

Docker Desktop 无法直连 kind 网桥时，可从集群内验证同一个 VIP。若 Service 显示 `80:31234/TCP`，也可以将地址换成可达节点的 `节点IP:31234`，单独检查 NodePort 路径。

```bash
kubectl -n gateway-check run probe --rm -i --restart=Never --image=curlimages/curl:8.12.1 -- \
  -i -H 'Host: gw.example.com' http://172.18.0.101/
```

| 现象 | 检查方法 |
|---|---|
| 找不到 Gateway 资源 | `kubectl get crd gateways.gateway.networking.k8s.io`，确认 CRD 已建立 |
| GatewayClass 未被接受 | `kubectl -n kube-system logs deployment/cilium-operator --tail=80` |
| Programmed=False或地址为空 | `kubectl -n gateway-check describe gateway demo`，检查监听器、Service 事件和地址池 |
| 404 或 503 | 核对 Host 和路由绑定，再用 `kubectl -n gateway-check get endpointslices` 查看后端地址 |

### 清理测试资源

仅删除本次创建的命名空间。若使用了示例地址池，确认不再使用后再删除。保留集群共享的 Gateway API CRD 和 GatewayClass。

```bash
kubectl delete namespace gateway-check
# 仅在本次创建了测试地址池时执行
# kubectl delete -f docs/examples/cilium/gateway-pool.yaml
```

参考 [Helm upgrade 参数](https://helm.sh/docs/helm/helm_upgrade/)、[Cilium Ingress](https://docs.cilium.io/en/stable/network/servicemesh/ingress/)、[1.20.5 Chart 参数](https://github.com/cilium/cilium/blob/v1.20.5/install/kubernetes/cilium/values.yaml)、[LB IPAM](https://docs.cilium.io/en/stable/network/lb-ipam/) 和 [L2 Announcements](https://docs.cilium.io/en/stable/network/l2-announcements/)。
