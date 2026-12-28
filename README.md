<p align="center">
  <img src="docs/assets/banner.svg" alt="opskit：运维工具，随取随用" width="100%">
</p>

<p align="center">
  <a href="https://github.com/sxxpqp/opskit/actions/workflows/ci.yml"><img src="https://github.com/sxxpqp/opskit/actions/workflows/ci.yml/badge.svg" alt="Build and tests"></a>
  <a href="https://github.com/sxxpqp/opskit/releases/latest"><img src="https://img.shields.io/github/v/release/sxxpqp/opskit" alt="Latest release"></a>
  <a href="https://github.com/sxxpqp/opskit/releases"><img src="https://img.shields.io/github/downloads/sxxpqp/opskit/total" alt="Release downloads"></a>
  <a href="https://github.com/sxxpqp/opskit/stargazers"><img src="https://img.shields.io/github/stars/sxxpqp/opskit?style=flat" alt="GitHub stars"></a>
</p>

<p align="center">
  <strong>一个统一工具安装、Kubernetes 与高可用中间件部署、环境诊断、离线交付和备份的 Go 运维工具箱。</strong><br>
  Go / Docker / containerd / kubectl / Helm · Kubernetes SSH / kubeadm / Calico / Cilium / OpenEBS · kind / Ingress NGINX / KubeSphere / Argo CD · MySQL / Redis / MinIO / etcd / S3
</p>

<p align="center">
  <a href="#快速上手">安装与上手</a> ·
  <a href="#kubernetes-集群部署">Kubernetes 部署</a> ·
  <a href="docs/manual-kubeadm.md">组件下载与手动部署</a> ·
  <a href="docs/cilium.md">Cilium</a> ·
  <a href="docs/openebs.md">OpenEBS Operator</a> ·
  <a href="#工具与运行时安装">工具安装</a> ·
  <a href="docs/self-update.md">自更新与 MinIO 发布</a> ·
  <a href="#镜像源与下载">镜像源</a> ·
  <a href="#检查与备份">检查与备份</a> ·
  <a href="docs/mysql-backup.md">MySQL 备份</a> ·
  <a href="docs/operations.md">诊断、归档与恢复校验</a> ·
  <a href="docs/middleware.md">高可用中间件</a> ·
  <a href="docs/middleware-requirements.md">中间件需求与进度</a> ·
  <a href="docs/kubeblocks.md">KubeBlocks 中间件</a> ·
  <a href="#下载">下载</a> ·
  <a href="docs/configuration.md">配置指南</a> ·
  <a href="#近期更新">近期更新</a>
</p>

<!-- LATEST_RELEASE_START -->
**当前最新正式版：[v0.1.28](https://github.com/sxxpqp/opskit/releases/tag/v0.1.28)**

新版本已发布，详细变化见对应 Release 说明。

→ [选择系统与架构下载](#下载) · [使用 Nexus 备用入口](#下载) · [查看近期更新](#近期更新)
<!-- LATEST_RELEASE_END -->

## opskit 能做什么

opskit 将工具安装、Kubernetes 部署、镜像源设置、健康检查和备份收进同一个 Go 命令行工具，通过 YAML 管理节点、版本和下载源。以下说明对应当前 main；下载版本的具体变化见对应 Release。

| 能力 | 当前支持 |
|---|---|
| Kubernetes 集成测试 | [Docker SSH 与 kind](docs/k8s-docker-e2e.md) 检查节点预检和集群就绪。[kubeadm 安装实验](docs/k8s-real-install-e2e.md) 已完成 init，Calico 和集群就绪仍待验证。 |
| Kubernetes 部署 | 原生 SSH + kubeadm，单控制平面与可选工作节点、自动加入、Calico 安装及 Ready 检查 |
| 分步准备与诊断 | 按组件下载 Linux amd64／arm64 文件并复用校验通过的缓存、附带 kubelet systemd 配置；前置依赖自动补齐、SSH 只读预检、状态查询、Calico 独立安装 |
| 本机环境诊断 | doctor 按 local／kind／k8s／backup 场景检查配置、命令、下载目录和部署锁；可选检查下载根地址可达性 |
| 高可用中间件 | MySQL 三节点 InnoDB Cluster + Router、Redis 三主三从、MinIO 四节点 + HAProxy；Docker 容器验证或 SSH 多主机编排，MySQL 显式完整停机恢复 |
| KubeBlocks 中间件 | 固定版 Operator 与 MySQL/Redis/MinIO 定义；持久化 Cluster 渲染、创建和状态检查，默认强制节点分散与保护删除 |
| 离线归档 | bundle 导出／导入／校验已下载组件，可附带用户准备的镜像归档和系统包；逐文件 SHA-256、缺失与损坏检查 |
| OpenEBS 存储 | 支持旧版 3.x Operator 与独立 LocalPV 4.x Hostpath，支持带存储依赖检查的卸载，可显式设置默认 StorageClass |
| 组件版本配套 | 按 Kubernetes 次版本选择固定运行时组合，支持显式覆盖与兼容校验 |
| 工具安装 | Go SDK、kubectl、kind，指定版本、下载校验与命令入口配置 |
| 容器运行时 | Docker 脚本／二进制、containerd + runc + CNI plugins、cri-dockerd |
| Cilium（待发布） | kind 无默认 CNI 模式，首次安装前检查节点 Pod CIDR，默认开启 Ingress，可按需开启 Gateway API，见 [操作手册](docs/cilium.md) |
| kind 与 KubeSphere | kind 创建／状态／日志／删除／context 切换；创建时可安装缺失工具、设置宿主机 API 地址并配置节点 containerd 镜像源；KubeSphere v3.4.1 安装 |
| 镜像源 | Docker、containerd、Go、npm、pip、Maven，备份后写入，支持预览 |
| 检查与备份 | etcd 成员与健康检查、快照；S3 检查、上传、列举、下载与内容回读校验；本地备份校验、清理预览和上传失败保护 |
| MySQL 逻辑备份 | 本地客户端或 Docker 镜像执行，指定单库或多库、表引擎预检、流式 SQL／gzip、SHA-256 清单及可选 S3 上传 |
| 命令行与交付 | Cobra 中文帮助、Shell 补全、统一可选 JSON 结果；Windows／Linux／macOS 的 amd64／arm64 构建 |

## 快速上手

### 使用 Go 安装

已有 Go 环境可直接安装，当前代码要求 Go 1.26.2 或更新工具链：

```sh
go install github.com/sxxpqp/opskit/cmd/opskit@latest
opskit version
opskit config init
```

`@latest` 安装 Go 模块解析到的最新可用版本，并非 main 分支。固定版本安装可使用 `@v0.1.15`。后续更新可再次执行安装命令。

命令安装到 `go env GOBIN` 指定目录；未设置时使用 `go env GOPATH` 下的 `bin`（通常为 `~/go/bin`，Windows 为 `%USERPROFILE%\go\bin`），请将其加入 PATH。Go 构建需能访问模块源及依赖。

### 下载可执行文件

以 Linux amd64 为例，其他系统和 Nexus 备用入口见[下载表](#下载)：

```sh
curl -fL https://github.com/sxxpqp/opskit/releases/download/v0.1.13/opskit_linux_amd64 -o opskit
chmod +x opskit
./opskit version
./opskit config init
```

按对应 Release 的 `checksums.txt` 核对 SHA-256。需要所有用户使用时，校验后执行 `sudo install -m 0755 ./opskit /usr/local/bin/opskit`，将实体文件放入公共 PATH，父目录保持可遍历。生成配置后编辑 `config/config.yaml`，再执行所需命令；模板中的节点、私有代理地址、证书路径和凭据需要按环境填写。

### 常用命令

```sh
opskit --help
opskit update --check
opskit doctor --profile kind
opskit kind create --setup --host-ip 192.168.1.20
opskit middleware deploy --engine redis --dry-run
opskit kubeblocks deploy --engine redis --dry-run
opskit k8s create --help
opskit k8s download --components kubeadm,kubelet,kubectl,crictl --dry-run
opskit k8s check
opskit k8s create --dry-run
opskit k8s create
opskit kubectl install --version v1.24.7
opskit go install --version 1.26.2
opskit helm install --version v3.19.4
opskit argocd install --kubeconfig ./prod.kubeconfig
opskit cilium install --kubeconfig ./prod.kubeconfig --api-host 10.0.0.10 --api-port 6443
opskit mirror containerd --dry-run
opskit etcd check --timeout 30s
opskit s3 check --timeout 15s
opskit etcd backup
opskit mysql backup --database app --dry-run
opskit backup prune --directory ./data/backups/etcd
opskit s3 list --prefix etcd/ --limit 20
opskit doctor --profile local --output json
```

安装、集群创建与 mirror 默认执行，预览使用 `--dry-run`，不接受旧 `--apply`。`k8s create --dry-run` 只检查配置、展示计划，不连接 SSH 或下载安装。

查看命令组帮助用 `opskit kind --help`，具体参数用 `opskit kind create --help`。Shell 补全支持 `opskit completion bash|zsh|fish|powershell`，任选一个 Shell；加载方法见[配置指南](docs/configuration.md#cobra-命令与-shell-补全)。

## 配置文件

```sh
opskit config init                         # 生成 config/config.yaml，不覆盖已有文件
opskit config init --config ./staging.yaml
opskit k8s create --config ./staging.yaml --dry-run
```

- 从当前工作目录读取 `config/config.yaml`；默认文件不存在时回退 `opskit.yaml`，不合并两份文件。
- 优先级为显式参数 > 对应组件支持的环境变量 > YAML > 内置模板默认值；支持项见[配置指南](docs/configuration.md)。
- YAML 中相对路径以配置文件所在目录为准；命令行相对路径以当前工作目录为准。
- 拒绝未知字段、重复字段和多个 YAML 文档。更新模板不会改写已有配置，可生成新文件后对照迁移。
- 版本按安装类型隔离：`go.version`、`kind.version`／`kind.kubernetes.version`、`k8s.kubernetes.version`。

完整模板：[config.example.yaml](config.example.yaml)。工具下载源在 `install`，KubeBlocks 文件 URL／摘要在 `kubeblocks`，镜像代理在 `mirrors`，中间件镜像引用在 `middleware` 或固定 addon 中。请勿将真实密码、密钥或 kubeconfig 提交到仓库。

## Kubernetes 集群部署

不依赖或调用 KK；使用类似 KK 的 hosts、roleGroups 和组件版本配套方式。只需指定 Kubernetes 版本与运行时，kubeadm／kubelet／kubectl 使用同一版本：

```yaml
k8s:
  name: sxxpqp
  hosts:
    - {name: master1, address: 192.168.10.10, internalAddress: 192.168.10.10, port: 22, user: kh, passwordEnv: MASTER1_PASSWORD}
  roleGroups:
    etcd: [master1]
    master: [master1]
    # worker: [worker1, worker2]
  controlPlaneEndpoint:
    address: "" # 默认采用 master 的 internalAddress
    port: 6443
  kubernetes:
    version: v1.24.7
    containerManager: containerd
    clusterName: cluster.local
```

这是完整模板中 `k8s` 的部分字段，请在生成的配置上修改。启用 worker 时同时添加对应 hosts 和角色成员。支持密码、私钥和 SSH Agent；普通用户 sudo 默认复用 SSH 密码，可通过 `sudoPassword`／`sudoPasswordEnv` 覆盖；没有可用密码时要求免密 sudo。SSH 默认直接连接，不读写 known_hosts；可为各主机设置 `hostKeySHA256` 固定校验指纹。

### 自动配套版本

| Kubernetes | containerd | runc | Docker |
|---|---|---|---|
| 1.24～1.29 | v1.7.28 | v1.3.3 | v28.5.2 |
| 1.30 | v2.2.6 | v1.3.6 | v29.6.2 |

CNI plugins 固定 v1.9.1，cri-dockerd 固定 v0.4.7；crictl 按 Kubernetes 次版本选择。运行时使用 KK 组件表的 Docker 内置 containerd／runc 配套组合，固定在代码中，不运行时查询 latest。可选 `k8s.<组件>.version` 覆盖默认值。创建集群、按 Kubernetes 版本下载或安装 containerd、使用 kubeadm 初始化或加入节点时，都使用程序中的 Kubernetes／containerd 兼容规则。完整表见[配套版本指南](docs/configuration.md#kubernetes-组件自动配套版本)。

### 部署流程与边界

1. 全节点检查 SSH、sudo、Linux amd64／arm64、systemd 和已有集群保护。
2. 管理机按架构下载并校验组件，准备网络清单。
3. 使用节点现有 apt-get／dnf／yum 安装缺失系统依赖，再分发二进制、准备内核参数与运行时镜像源。
4. 初始化控制平面、安装网络、自动加入工作节点，等待 Calico 与配置节点 Ready。

```sh
opskit k8s create --dry-run
opskit k8s create
# 部署完成后，使用管理机保存的配置
export KUBECONFIG="$HOME/.opskit/clusters/sxxpqp/kubeconfig"
kubectl get nodes -o wide
```

`network.manifest` 留空时安装固定 Calico v3.26.5，校验官方 SHA-256、按 Pod CIDR 渲染并等待就绪；当前自动路径仅支持 Kubernetes 1.24～1.28。1.29～1.30 或其他网络设置需提供经过验证的本地清单。存储驱动需单独准备，KubeSphere 默认关闭。

仅支持单控制平面、同节点 etcd 和可选工作节点，不提供 HA、升级或集群删除。已初始化或已加入集群的节点禁止隐式修改目标版本／网络。未开始初始化或加入的节点可在实际工具版本及磁盘检查通过后更新部署指纹；旧版早期控制平面初始化因错误 Endpoint 超时，且新地址为 master 本机地址、TLS/API 和未初始化状态检查通过时，重新执行 `k8s create` 可修正 Endpoint 并续跑剩余 kubeadm 阶段，不 reset、不删除 etcd 或镜像。留空 `k8s.controlPlaneEndpoint.address` 自动采用 master 的 internalAddress；已尝试 init 但未记录 CA、且经检查所有控制平面文件、etcd 数据、kubelet 数据和 CRI 容器/沙箱均已清理的 master 可自动恢复为未初始化状态；空 manifests 目录不会阻止重新初始化。不清理任何已有数据。恢复路径尚需真实节点验收。`k8s create` 不能代替集群升级或 reset。同版本的独立 kubectl 可复用，其他半安装或不受管理的集群状态会停止部署。

Linux 同架构管理机可分发当前 opskit；macOS／Windows 或异构管理需提供相同代码构建的 `k8s.deploy.nodeBinaries`。管理机保存阶段日志和 kubeconfig，不覆盖用户默认 kubeconfig。系统包安装依赖节点网络及软件源，已有组件不主动升级。

`opskit kubeadm install|prepare|init|join` 为本地维护入口，具体操作与参数见[部署指南](docs/configuration.md#k8s-ssh-集群部署)。K8s v1.24.7 + containerd v1.7.28 + Calico v3.26.5 已通过 Ubuntu 单节点自动部署、续跑、DNS、Service 和同节点网络策略测试，详见[验收记录](docs/k8s-validation-2026-10-24.md)；两节点同组合结果见[补充验收记录](docs/validation-2026-10-28.md)；其他版本组合与生产恢复仍需验收。

### OpenEBS 存储安装

源码版（待发布）首次安装 3.x 时可执行 `opskit openebs install --provisioner-image swr.cn-north-4.myhuaweicloud.com/ddn-k8s/docker.io/openebs/provisioner-localpv:3.4.0`。校验下载清单后仅在内存替换 LocalPV 镜像，保留 3.4.0 标签；与 `--manifest`、`--hostpath-only` 互斥。卸载沿用默认清单。默认 3.x 安装等待 LocalPV Deployment 失败时会提示换源命令；已有 Deployment 请直接更新其镜像。

用于为 KubeSphere v3.4.1 准备存储时，首次安装 OpenEBS 加 `--set-default`，再执行 `opskit kubesphere install --version v3.4.1 --storage-class openebs-hostpath`。完整预检与已安装 OpenEBS 的处理步骤见[衔接指南](docs/openebs.md#为-kubesphere-3x-准备存储)。

```sh
opskit openebs install --kubeconfig /etc/kubernetes/admin.conf --dry-run
opskit openebs install --kubeconfig /etc/kubernetes/admin.conf
opskit openebs uninstall --kubeconfig /etc/kubernetes/admin.conf --dry-run
```

新增独立 Hostpath 路径（待发布）：`opskit openebs install --hostpath-only --set-default`，使用内嵌 LocalPV 4.3.0 + linux-utils 4.2.0，仅部署 Hostpath，不需要 Helm、NDM 或下载外部 YAML。使用同一参数卸载；旧版安装仍使用原命令。自定义镜像可下载[清单](internal/app/openebs-hostpath.yaml)，修改镜像后通过 `--manifest` 安装。新版镜像拉取与 Kubernetes 1.24 实际 PVC 验证尚待完成。

仅用于首次安装。默认仍使用固定官方 3.x Operator 清单，安装 NDM 和 Local PV Hostpath／Device；默认不修改默认存储类，首次安装可加 `--set-default` 显式设置 `openebs-hostpath`，有其他默认类时拒绝。不部署 cStor／Jiva／Mayastor，不自动使用裸盘。通过 `install.openebs.operator_url` 与 `sha256` 配置下载，复用统一下载缓存；支持 `--manifest` 本地清单。默认等待 CRD 与工作负载就绪。Local PV 是节点本地存储，不提供跨节点副本。此入口不使用 Helm，也独立 Hostpath 路径也不安装 OpenEBS 4.x 完整 Helm 套件。步骤与验证方法见[OpenEBS 指南](docs/openebs.md)。

`opskit openebs uninstall` 使用安装时的 Operator 清单。检查全局 PVC、PV 和 BlockDeviceClaim，通过后移除该清单的已应用组件，保留命名空间和节点数据目录。确认预览后去掉 `--dry-run` 执行。详见[卸载与存储检查](docs/openebs.md#卸载)。

### 只下载组件与手动 kubeadm 部署

```sh
# 默认只下载 kubeadm、kubelet、kubectl、crictl，不连接 SSH 或安装
opskit k8s download --arch amd64 --download-dir ./downloads
# 按需添加 Calico 清单和运行时包；可在 Windows/macOS 上准备 Linux 文件
opskit k8s download --components kubeadm,kubelet,kubectl,crictl,containerd,runc,cni-plugins,calico --arch arm64
# etcd 工具包需显式选择版本；此处仅为历史版本下载示例
opskit k8s download --components etcd --etcd-version v3.5.5

# SSH 只读预检：节点环境、初步已有集群保护、磁盘及缺少的系统工具
opskit k8s check
# 自行安装组件并执行 kubeadm init 后，再独立安装 Calico
opskit calico install --kubeconfig /etc/kubernetes/admin.conf
opskit k8s status --kubeconfig /etc/kubernetes/admin.conf
```

下载结果位于独立 `k8s-<版本>-linux-<架构>-<任务标识>` 目录，按组件保留原文件名、上游校验文件及 `downloads.json`；选择 kubelet 时附带 `kubelet.service` 和 `10-kubeadm.conf`。所有选中资源成功后才提供完成目录。Docker／cri-dockerd 只记录本地摘要，其余二进制核对上游摘要。下载不包含容器镜像或系统软件包，也不自动安装外置 etcd；kubeadm 默认使用自身管理的 etcd 镜像。

Calico 独立入口沿用 v3.26.5 / Kubernetes 1.24～1.28 边界，核对实际服务端版本、kubeadm Pod CIDR 和已识别的 CNI；默认等待就绪，拒绝替换已有网络。`--manifest` 可使用下载目录中的 `calico/network.yaml`。`k8s status` 使用 kubeconfig 查询节点 Ready 和系统 Pod，节点为空或未 Ready 返回非零；`k8s check` 不验证节点间端口连通性或镜像可拉取性。完整步骤与参数见[手动 kubeadm 指南](docs/manual-kubeadm.md)。

## 工具与运行时安装

所有安装入口保留显式 `--version`；默认直接执行，预览追加 `--dry-run`。

```sh
opskit go install --version 1.26.2
opskit kubectl install --version v1.24.7
opskit helm install --version v3.19.4
opskit kind install --version v0.17.0
# 以下运行时路线按需选择，不要在同一节点重复安装
opskit containerd install --version v1.7.28
opskit containerd install --version v2.2.7 --dry-run
opskit docker install --version v28.5.2 --method binary
opskit cri-dockerd install --version v0.4.7
```

- Go 安装完整 SDK，校验发布 SHA-256 和实际版本，将 SDK 的 bin 加入 PATH，go／gofmt 使用实体文件，并设置 `mirrors.go` 中的 GOPROXY。
- Helm 安装官方二进制并校验 SHA-256，与 kubectl／kind 共用暂存目录、实体命令目录和 PATH 检查，默认版本 `v3.19.4`。
- kind／kubectl 支持校验暂存目录、实体命令目录和 PATH 检查；所有平台均移动实体文件，Unix 权限为 `0755`。Go／kubectl／kind 各自支持的平台以命令帮助为准；kind 不支持 Windows ARM64。
- 运行时安装要求 Linux + systemd，拒绝覆盖已有运行时；Docker 支持官方脚本和静态包。Docker 安装会配置 inotify 最低限额，保留更高值。
- 独立运行时安装与 `k8s create` 的职责不同：主机网络准备、Calico 和集群初始化由部署流程处理。

安装参数、校验限制与入口路径见[配置指南](docs/configuration.md)。

## opskit 自更新

当前代码新增 `opskit update --check`、`opskit update`、`--version` 和 `--download-only`，从 MinIO 桶域名读取签名清单并下载固定版本。Linux/macOS 支持实体文件替换、备份和失败恢复，权限 `0755`；Windows 支持检查与校验下载，退出后手动替换 exe。不会在部署或备份过程中自动升级，也不修改现有配置。

发布 CI 使用 GitHub Secrets 保存 MinIO API 地址、上传凭据和签名私钥，上传并公开回读校验成功后才更新 stable 清单。默认桶 `opskit`、下载域名 `https://opskit.sxxpqp.top`，CI 默认使用桶域名寻址（`MINIO_PATH_STYLE=false`），避免根域名的网站跳转；发布工具支持普通请求体上传，兼容 MinIO 单块限制，并提供独立同步工作流重传已有 Release；已通过独立同步工作流完成 v0.1.19 的真实 MinIO 上传、八个发布文件回读和客户端签名检查。配置项、Secrets 清单和权限设置见 [MinIO 发布与自更新指南](docs/self-update.md)。

## kind 与 KubeSphere

```sh
opskit kind install --version v0.17.0
opskit kubectl install --version v1.24.7
opskit kind create --version v1.24.7 --workers 2 --dry-run
opskit kind create --version v1.24.7 --workers 2 --ingress-version v1.8.4
opskit kind ingress verify
opskit kind status
opskit kind logs
opskit kind use
opskit kind unuse
opskit kind delete --dry-run
```

kind 使用配置中的名称，`--name` 可覆盖；已有同名集群不自动重建。模板映射宿主机 `0.0.0.0` 上的 80／443／30880，端口可配置。默认从 Nexus 下载 Ingress NGINX v1.8.4 的 Kind 清单，节点就绪后部署并等待 Controller 就绪。创建时默认关闭冒烟测试。用 `--ingress-verify=true` 开启，或用 `opskit kind ingress verify` 验证已有集群的 HTTP／HTTPS 路由。用 `--ingress=false` 跳过 Ingress 安装。详见 [Kind Ingress 配置](docs/configuration.md#kind-ingress-入口端口)。

```sh
opskit mirror containerd --kind kubesphere-341
opskit kubesphere install --version v3.4.1 --kind kubesphere-341 --dry-run
opskit kubesphere install --version v3.4.1 --kind kubesphere-341
```

自建集群不传 `--kind`，默认读取 `KUBECONFIG` 或 `~/.kube/config` 的 current-context，支持显式 `--kubeconfig`／`--context`。KS 当前使用内嵌 v3.4.1 清单，要求 Kubernetes 1.20～1.26、节点 Ready、cluster-admin 以及可用 StorageClass；不自动安装存储。已有实例不覆盖，安装器、core 状态和核心 Deployment 共用总超时（默认 45 分钟）。

初始密码通过 `k8s.kubesphere.password` 或 kind 对应配置设置，要求大小写字母和数字；成功摘要默认隐藏密码，显式 `--show-password` 或对应 `showPassword: true` 才显示。不会生成密码文件。详细说明见[配置指南](docs/configuration.md)。

kind、kubectl 和 Helm 校验成功后将实体文件移入 PATH 命令目录（Linux root 通常为 `/usr/local/bin`），设置 `0755` 权限。`--bin-dir` 为校验暂存目录，`--link-dir` 指定最终目录；重新安装可替换 opskit 管理的旧软链接。Go 保留完整 SDK 并将其 `bin` 加入 PATH，go/gofmt 设置 `0755`；root 默认安装到 `/usr/local/lib/opskit/go/go<版本>`，使用 `--install-dir` 指定完整 SDK 位置。

待发布的 Helm CLI 安装入口支持用 `opskit helm install --dry-run` 预览，再执行 `opskit helm install`。可用 `--version v3.19.4` 指定版本。安装时校验归档摘要、目标平台的完整文件路径和实际版本，下载源与缓存配置见 [Helm 安装](docs/configuration.md#helm-安装)。

安装 kind 时会检查 PATH 中的 kubectl 和 Docker，缺少时给出安装指引，kind 自身仍可先安装。kubectl 提示使用配置的 `kind.kubernetes.version`（有配置时）；例如 `opskit kubectl install --version v1.24.7`。Linux 的 Docker 可通过 `sudo opskit docker install` 安装（用 `--help` 查看版本等参数），Windows/macOS 可使用 Docker Desktop 的 Linux 容器。常规创建流程缺少 kubectl、Docker 或 kind 时会返回依赖安装指引；自定义 kind 路径不可用时会显示该路径，并提示通过 `--kind-bin` 修正。Docker 不可用时提示启动并用 `docker info` 检查，保留原始错误便于排查。`kind create --dry-run` 不要求已安装这些工具。

## Cilium 网络与入口

[用 Helm 安装或升级 Cilium](docs/cilium.md#用-helm-部署-cilium) · [用 Helm 开启 Ingress](docs/cilium.md#用-helm-开启-ingress) · [验证 HTTP 路由](docs/cilium.md#部署测试应用) · [NodePort](docs/cilium.md#nodeport) · [云 LB 与裸机 VIP](docs/cilium.md#loadbalancer) · [hostNetwork](docs/cilium.md#hostnetwork) · [Gateway API 安装与验证](docs/cilium.md#gateway-api)

```sh
opskit cilium install --kubeconfig ./cilium-lab.kubeconfig \
  --api-host cilium-lab-control-plane
opskit cilium enable gateway --kubeconfig ./cilium-lab.kubeconfig

opskit cilium install --kubeconfig ./prod.kubeconfig \
  --context kubernetes-admin@kubernetes --api-host 10.0.0.10 --api-port 6443
opskit cilium enable gateway --kubeconfig ./prod.kubeconfig
```

`cilium install` 使用固定 Chart 版本完成 kube-proxy replacement、Kubernetes IPAM、Hubble Relay/UI，并默认开启 Ingress 控制器（`shared` 模式 + `NodePort` 入口），`l7Proxy=true` 同时部署 `cilium-envoy` DaemonSet。安装前要求 Kubernetes 1.24 及以上，每个节点已分配有效的 Pod CIDR，且集群没有既有 CNI 或 kube-proxy DaemonSet；kind 测试集群用 `--cni cilium` 创建可跳过 kindnet、kube-proxy 和默认 Ingress NGINX。`enable` 复用已安装 Release 的 Chart 版本和 values，只追加 Ingress 或 Gateway API 开关。Gateway API 会为每个 Gateway 生成 LoadBalancer Service，需集群提供 LB 实现或 Cilium LB IPAM 地址池，否则 Gateway 保持 `PROGRAMMED=False`。kind 与标准集群的准备、入口地址来源和验证方式见 [Cilium 安装与入口](docs/cilium.md)。

## Argo CD

```sh
opskit argocd install --kubeconfig ./prod.kubeconfig
```

在 Kubernetes 1.28～1.31 安装 Argo CD v2.14.21 非 HA 清单，使用固定 `argocd` 命名空间，等待三个 CRD `Established` 和核心工作负载就绪。可用 `--manifest` 指定本地清单，或用 `--manifest-url` 覆盖下载地址。

## 高可用中间件（v0.1.15）

新增 `opskit middleware render/deploy/status/recover`，参考 linux 项目的 Docker／裸机集群方案，使用统一 `middleware` YAML 配置。`docker` 模式在单 Engine 内验证进程故障，`ssh` 模式分发到不同 Linux 主机；本轮实际 Docker 故障和恢复结果见[验收记录](docs/middleware-validation-2026-10-28.md)。镜像、各组件密码环境变量和多主机示例见[使用指南](docs/middleware.md)。

Kubernetes 路线提供 `opskit kubeblocks install/render/deploy/status`：首次安装从 Nexus 下载固定版 Operator 和 addon 文件，创建保护删除、持久化和默认强制反亲和的集群。部署会在预检通过后创建缺失的 namespace，StorageClass 可显式指定或使用集群默认。安装支持 Helm 3 和 Helm 4。连接方式、配置与实验限制见[KubeBlocks 指南](docs/kubeblocks.md)。两条路线均不复制 linux 项目的生产凭据。

```sh
opskit middleware render --engine mysql --directory ./data/mysql-ha
opskit middleware deploy --engine mysql --directory ./data/mysql-ha
opskit middleware status --engine mysql --directory ./data/mysql-ha
# 全部成员停机后，启动已有容器，再显式恢复
opskit middleware recover --engine mysql --directory ./data/mysql-ha
```

Docker／SSH 实际部署前须设置相应组件的密码环境变量；KubeBlocks 凭据由 Operator 生成。默认不发布宿主机端口，不提供跨主机 VIP、镜像自动升级、密码轮换或数据删除。Kafka、MongoDB 等其他引擎仍为后续计划。

## 镜像源与下载

```sh
opskit mirror docker --dry-run
opskit mirror docker
opskit mirror containerd
opskit mirror go
opskit mirror npm
opskit mirror pip
opskit mirror maven
```

镜像源统一读取顶层 `mirrors`。containerd 保留各 registry 的 endpoint、路径和 TLS 设置；Docker 使用 `mirrors.docker`／`docker_insecure_registries`。`k8s.registry.imageRepository` 仅指定 kubeadm 系统镜像仓库，不替代运行时代理配置。

Docker 拉取 Docker Hub 镜像时首选 `https://mirror.sxxpqp.top`，备用 `https://hub.sxxpqp.top`。containerd 的 `docker.io` 使用 `https://mirror.sxxpqp.top`，设置 `override_path: false` 以使用标准 `/v2/` 路径。其他仓库代理保持不变。已有配置请按模板更新 `mirrors` 后执行对应的 mirror 命令。

mirror 默认备份后写入。标准 Linux Docker 配置写入后自动重启并检查服务；宿主机 containerd 单独执行 mirror 后需安排重启，`k8s create` 会自动重启选定运行时。kind 节点逐台重启并检查 CRI。Go／npm／pip／Maven 配置不会改写当前终端的环境变量。

工具与运行时安装源由 `install.<组件>` 配置，CLI 或对应组件环境变量可覆盖。Cilium Chart 和 Gateway API 清单分别使用 `cilium.chart_repo`、`cilium.gateway_crds_url`。模板的 Go SDK 包使用阿里云源、校验元数据使用 Go 官方地址；Kubernetes 二进制和 GitHub 发布包使用现有 Nexus 代理。内网地址需当前环境可达，Nexus 是上游代理缓存，首次请求可能回源。

Calico 支持 `install.calico.download_base` 主源及 `fallback_bases` 备用根地址列表，下载失败依次切换，单源最多 60 秒，摘要不匹配立即停止。OpenEBS 默认直用 Nexus，并通过 `install.openebs.fallback_urls` 保留 Nexus 备用；手动改用其他主源后，失败或 60 秒超时会回退，重复地址去重，摘要不匹配不回退。通用下载遇到 HTTP 502／503／504 最多尝试 3 次，等待 2 秒、4 秒，并受命令总超时约束；持续 504 仍需排查代理回源。

下载保留在 `install.download_dir`（默认 `~/.opskit/downloads`）。同一根目录内，`k8s download`、`k8s create` 与组件安装共用按 URL 区分的缓存，每次复用前检查本地 SHA-256，缺失或损坏时重新下载，安装仍执行原有上游摘要校验。JSON 发布元数据和安装脚本每次重新获取。切换用户或使用 sudo 时请显式配置相同的下载目录。配置示例和证书选项见[下载源指南](docs/configuration.md#下载源配置)。

## 检查与备份

```sh
opskit etcd check --timeout 30s --probe-timeout 5s
opskit s3 check --timeout 15s
opskit s3 check --key manual/snapshot.db --timeout 15s
opskit etcd backup
opskit s3 upload --key manual/snapshot.db ./snapshot.db
```

etcd 检查报告成员、投票节点、learner、健康节点、Leader 和版本；S3 检查访问桶与可选对象，HEAD 检查不证明写入权限。输出 JSON，部分节点异常也会返回非零退出码。字段与退出码见[检查指南](docs/checks.md)。

etcd 快照依赖单独安装且版本匹配的 `etcdctl`。模板为 kubeadm 常见控制平面提供证书路径，其他发行版或外置 etcd 需自行调整。每个任务保存独立 `snapshot.db` 和 `manifest.json`，记录大小、SHA-256 和上传状态；失败快照保留 `.partial`，上传失败保留完整本地快照。

MySQL 备份保留本地官方 `mysql`／`mysqldump` 方式，并支持通过 MySQL Docker 镜像执行，免装本地客户端。已在 Windows Docker Desktop + MySQL 8.4.13 完成指定测试数据的备份与隔离恢复；8.0、本地客户端及其他环境仍需验收。编辑 `mysql` 配置，设置密码环境变量后执行：

```sh
opskit mysql backup --database app --dry-run
# 先在当前终端安全设置 MYSQL_BACKUP_PASSWORD，再执行备份
opskit mysql backup --database app
opskit mysql backup --database app --database logs --gzip=false
# Docker 镜像方式；镜像版本按服务端选择，地址需从容器内可达
opskit mysql backup --client-mode docker --host mysql.example.com --database app
# Linux 宿主机本地数据库可显式选择 host 网络
opskit mysql backup --client-mode docker --docker-network host --host 127.0.0.1 --database app
```

默认事务模式、gzip、包含存储过程／事件／触发器，拒绝检测到的非 InnoDB 表；并发 DDL 和非事务表的一致性不受保证。每个任务保存 `backup.sql.gz`（或 `.sql`）及 v1 清单；失败保留 `.partial`，有效本地文件不因上传失败删除。默认要求 TLS，密码通过受限权限的临时客户端文件传入并清理；Docker 模式只读挂载该配置与 TLS 文件。镜像源统一配置于 `mysql.docker.image`，支持私有仓库/代理和固定 digest；Docker bridge 网络中的 localhost 指向客户端容器，连接 Docker Desktop 宿主机可用 `host.docker.internal`。S3 沿用下方统一配置；完整配置、限制与隔离恢复步骤见[MySQL 备份指南](docs/mysql-backup.md)。

**清理历史备份前请核对远端清单。** 当前源码在 MySQL 或 etcd 数据对象与远端清单都通过 S3 HEAD 校验后，才将本地任务标为 `verified-metadata`。`backup prune` 跳过 `pending` 和 `failed` 任务。旧版本的成功标记只覆盖数据对象，已有清单不会自动更新。详见[清理规则](docs/operations.md)。

通过 `s3.provider: minio|aws|custom` 选择厂家，只填写对应配置块。bucket 留空仅本地备份，即使已配置 endpoint 也不启用上传；填写 bucket 后自动上传。支持块内凭据或 AWS SDK 默认凭据链。上传默认禁止覆盖，完成后 HEAD 核对长度和 SHA-256 metadata；这不等于内容回读验证。模板不自动创建桶，也不清理旧备份。

```sh
# 快照状态与恢复仅在隔离环境验收
etcdutl snapshot status ./snapshot.db -w table
etcdutl snapshot restore ./snapshot.db --data-dir ./restore-test
```

Vagrant 中已验证独立 etcd 的备份、S3 上传／下载后隔离恢复及两条合成数据的读回；该结果不等于生产 Kubernetes 的 etcd 灾难恢复验收。配置与凭据说明见[配置指南](docs/configuration.md)。SSH 部署日志不按密码内容全局替换，版本号和 IP 会正常显示；加入 token 仍脱敏，日志若包含命令自身输出的敏感内容需自行保护。

v0.1.15 的 `doctor`、`backup verify/prune`、`bundle export/import/verify` 和 `s3 list/download/verify` 使用方法见[运维与离线交付指南](docs/operations.md)。`backup prune` 默认只预览，不随备份自动清理；离线归档不自动解析镜像和系统软件包依赖，也不自动安装。`--output json` 为各命令提供统一结果封装，原生 JSON 放入 `result`，文本日志放入 `log`，诊断仍写 stderr。

## 下载

**[下载最新正式版](https://github.com/sxxpqp/opskit/releases/latest)** · [历史版本与发布说明](https://github.com/sxxpqp/opskit/releases)

按系统和架构下载单个可执行文件，无需解压。Linux／macOS 需 `chmod +x opskit`；Windows 文件名为 `opskit.exe`。x86_64 指 64 位，不提供 32 位 x86 包。下载表和顶部版本摘要由正式发布工作流维护。

<!-- DOWNLOAD_LINKS_START -->
### v0.1.28 下载：GitHub / Nexus 备用

同一行的主链接与备用链接指向同一版本。按系统和 CPU 架构下载，无需解压。

| 系统 | CPU 架构 | GitHub | Nexus 备用 |
|---|---|---|---|
| Windows | x86_64 / amd64 | [下载](https://github.com/sxxpqp/opskit/releases/download/v0.1.28/opskit_windows_amd64.exe) | [备用下载](https://nexus.sxxpqp.top/repository/raw-github/sxxpqp/opskit/releases/download/v0.1.28/opskit_windows_amd64.exe) |
| Windows | ARM64 / aarch64 | [下载](https://github.com/sxxpqp/opskit/releases/download/v0.1.28/opskit_windows_arm64.exe) | [备用下载](https://nexus.sxxpqp.top/repository/raw-github/sxxpqp/opskit/releases/download/v0.1.28/opskit_windows_arm64.exe) |
| Linux | x86_64 / amd64 | [下载](https://github.com/sxxpqp/opskit/releases/download/v0.1.28/opskit_linux_amd64) | [备用下载](https://nexus.sxxpqp.top/repository/raw-github/sxxpqp/opskit/releases/download/v0.1.28/opskit_linux_amd64) |
| Linux | ARM64 / aarch64 | [下载](https://github.com/sxxpqp/opskit/releases/download/v0.1.28/opskit_linux_arm64) | [备用下载](https://nexus.sxxpqp.top/repository/raw-github/sxxpqp/opskit/releases/download/v0.1.28/opskit_linux_arm64) |
| macOS | x86_64 / amd64 | [下载](https://github.com/sxxpqp/opskit/releases/download/v0.1.28/opskit_darwin_amd64) | [备用下载](https://nexus.sxxpqp.top/repository/raw-github/sxxpqp/opskit/releases/download/v0.1.28/opskit_darwin_amd64) |
| macOS | ARM64 / aarch64 | [下载](https://github.com/sxxpqp/opskit/releases/download/v0.1.28/opskit_darwin_arm64) | [备用下载](https://nexus.sxxpqp.top/repository/raw-github/sxxpqp/opskit/releases/download/v0.1.28/opskit_darwin_arm64) |

校验文件：[GitHub](https://github.com/sxxpqp/opskit/releases/download/v0.1.28/checksums.txt) · [Nexus](https://nexus.sxxpqp.top/repository/raw-github/sxxpqp/opskit/releases/download/v0.1.28/checksums.txt)

配置模板：[GitHub](https://github.com/sxxpqp/opskit/releases/download/v0.1.28/config.example.yaml) · [Nexus](https://nexus.sxxpqp.top/repository/raw-github/sxxpqp/opskit/releases/download/v0.1.28/config.example.yaml)

Nexus 为上游代理缓存，首次请求需回源；不是独立备份。首页链接随正式发布自动更新为最新版本的固定路径，避免 latest 缓存造成版本混淆。
<!-- DOWNLOAD_LINKS_END -->

## 验证范围与后续计划

自动化已覆盖版本解析、配置优先级、下载摘要、临时网关错误重试、Calico 备用源、SSH／sudo 和部署编排，CI 配置在 Ubuntu、Windows、macOS 执行 `go vet ./...` 与 `go test -race ./...`。单节点实际结果不等于完整生产验收，新运行时组合和多机部署仍需验证。

v0.1.15 的组件独立下载、SSH 预检、状态查询、Calico 独立安装及 MySQL 备份有自动化回归覆盖。Ubuntu 单节点已验证 9 个组件下载、自动部署与续跑、手动 kubeadm 初始化和独立 Calico 安装，以及 DNS／Service／同节点网络策略，详见[Kubernetes 验收记录](docs/k8s-validation-2026-10-24.md)。MySQL 镜像方式已在 Windows Docker Desktop + MySQL 8.4.13 验证 gzip／SQL、多库、文件摘要、真实 CA、错误 CA 拒绝和隔离恢复的数据及对象行为，详见[MySQL 验收记录](docs/mysql-validation-2026-10-22.md)；其他 MySQL 组合仍待验收。

- [x] Ubuntu 单节点 Kubernetes v1.24.7 + containerd v1.7.28 自动部署、DNS、Service 和同节点网络策略验收
- [x] 同组合的手动 kubeadm 初始化、Calico 独立安装及归属 / CIDR / 已有 CNI 保护
- [x] OpenEBS 3.x Operator 单节点安装、Hostpath PVC 供给与重建 Pod 后的数据读回（[记录](docs/openebs.md#实际验证2026-10-24)）
- [x] Vagrant 两节点 v1.24.7/containerd v1.7.28 部署与重跑、跨节点 DNS／Service／双向 Pod 通信和网络策略（[记录](docs/validation-2026-10-28.md)）
- [ ] Kind Ingress NGINX 的真实集群 HTTP／HTTPS 连通性验收
- [x] Helm 归档校验、Cilium 节点预检和 S3 清单上传失败保护的本地模拟测试
- [x] kind 三节点 v1.33.4 上 Cilium 1.20.5 的 kube-proxy replacement、Envoy 自动部署、Ingress NodePort 三节点连通，以及 Gateway API 启用与 LB IPAM 地址分配（[记录](docs/cilium.md)）
- [x] kind 三节点 v1.24.7 上 Cilium 1.20.5 的 Ingress 链路与 Gateway API 启用（低版本跳过 `ValidatingAdmissionPolicy` 并自建 GatewayClass），Gateway/HTTPRoute 经 LB IPAM 地址验证 Pod 内与跨节点 NodePort 访问
- [ ] Cilium 在真实 kubeadm 集群的安装，以及 Gateway API 对接外部 LoadBalancer 验收
- [ ] 其他版本、架构与更大规模集群验收
- [ ] Kubernetes 控制平面 HA、升级和集群删除能力
- [x] MySQL／Redis／MinIO 的 Docker 节点故障、入口切换与完整停机后数据恢复验证（[记录](docs/middleware-validation-2026-10-28.md)）
- [x] KubeBlocks 固定版安装、MySQL／Redis／MinIO Cluster 渲染、部署和状态命令
- [x] Vagrant 上 KubeBlocks 三类集群持久卷与 Pod 替换读写验收（允许同节点实验，非宿主机失效验收；[记录](docs/middleware-validation-2026-10-28.md)）
- [ ] 中间件跨物理主机故障验收、其他引擎与 Kubernetes 生产容量验收
- [x] 显式 update 检查、签名清单与校验下载；MinIO v0.1.19 真实上传、公开回读与客户端签名检查通过
- [ ] Windows 自动替换、beta 渠道、启动检查新版本并交互确认更新（[设计计划](go-opskit-design.md#14-2026-10-18-启动更新提示计划尚未实现)）
- [x] 独立 etcd／现有 MinIO 的上传下载、内容校验与合成数据隔离恢复；本地备份保留策略命令
- [ ] 生产 Kubernetes etcd 灾难恢复与远端保留策略
- [x] Windows Docker Desktop + MySQL 8.4.13 的镜像备份、CA 校验及指定测试数据的隔离恢复
- [ ] MySQL 8.0、本地客户端、Linux/macOS、最小权限账号及复杂一致性场景验收
- [ ] 在隔离 Linux Runner 验证 Docker 内 Calico 挂载传播、节点 Ready 和 CoreDNS
- [x] S3 下载、列举和内容回读校验

长期方向见[设计文档](go-opskit-design.md)和[M0 技术设计基线](docs/m0-design-baseline.md)，设计内容不代表已实现功能。

## 近期更新

在专用、可销毁的 Linux Docker 主机执行 `bash tests/e2e/docker/run.sh` 可运行 SSH 与 systemd 测试。kind 冒烟测试由独立 CI 作业执行。真实 kubeadm 安装仅在隔离环境按[实验指南](docs/k8s-real-install-e2e.md)启用。

待发布变更新增 `opskit helm install` 与 `opskit argocd install`：Helm 校验官方二进制 SHA-256 后移入 PATH 命令目录，Argo CD 固定 v2.14.21 非 HA 清单并等待 CRD 与工作负载就绪。新增 `opskit cilium install/enable`，默认开启 Ingress 控制器（`shared` + `NodePort`），并可通过 `enable gateway` 安装 Gateway API CRD 后开启控制器。

待发布变更新增独立 LocalPV Hostpath 4.3.0 安装／卸载路径（`--hostpath-only`）；保留 OpenEBS 3.x Operator 卸载命令，支持只读预览和存储依赖检查。KubeBlocks 部署支持默认 StorageClass 和自动创建业务 namespace，安装兼容 Helm 4。KubeBlocks 安装文件默认通过 Nexus 下载。

待发布变更修复了 MySQL、etcd 远端清单上传失败后本地备份仍可能被清理的问题。Kind Ingress HTTP／HTTPS 验证可单独运行或在创建时开启。独立安装 containerd 时，可按指定的上游发布标签解析 runc 和 CNI plugins 版本。

当前代码包含 MinIO 签名版本清单、CI 发布作业、显式自更新，以及公共 PATH 程序权限统一为 `0755`；发布工具修复和真实 MinIO 同步状态见自更新指南，正式版本以下方实际 Release 为准。`opskit update` 默认写入 PATH 可见目录：当前程序已在 PATH 中则原地替换，否则落到平台默认 PATH 目录（root 为 `/usr/local/bin`），并提示旧副本位置便于清理。

| 功能版本 | 变化 |
|---|---|
| [v0.1.28](https://github.com/sxxpqp/opskit/releases/tag/v0.1.28) | 新版本已发布，详细变化见对应 Release 说明 |
| [v0.1.27](https://github.com/sxxpqp/opskit/releases/tag/v0.1.27) | 新版本已发布，详细变化见对应 Release 说明 |
| [v0.1.26](https://github.com/sxxpqp/opskit/releases/tag/v0.1.26) | 新版本已发布，详细变化见对应 Release 说明 |
| [v0.1.25](https://github.com/sxxpqp/opskit/releases/tag/v0.1.25) | 新版本已发布，详细变化见对应 Release 说明 |
| [v0.1.24](https://github.com/sxxpqp/opskit/releases/tag/v0.1.24) | 新版本已发布，详细变化见对应 Release 说明 |
| [v0.1.23](https://github.com/sxxpqp/opskit/releases/tag/v0.1.23) | 新版本已发布，详细变化见对应 Release 说明 |
| [v0.1.22](https://github.com/sxxpqp/opskit/releases/tag/v0.1.22) | 新版本已发布，详细变化见对应 Release 说明 |
| [v0.1.21](https://github.com/sxxpqp/opskit/releases/tag/v0.1.21) | 新版本已发布，详细变化见对应 Release 说明 |
| [v0.1.20](https://github.com/sxxpqp/opskit/releases/tag/v0.1.20) | 新版本已发布，详细变化见对应 Release 说明 |
| [v0.1.19](https://github.com/sxxpqp/opskit/releases/tag/v0.1.19) | 新版本已发布，详细变化见对应 Release 说明 |
| [v0.1.18](https://github.com/sxxpqp/opskit/releases/tag/v0.1.18) | 新版本已发布，详细变化见对应 Release 说明 |
| [v0.1.17](https://github.com/sxxpqp/opskit/releases/tag/v0.1.17) | 新版本已发布，详细变化见对应 Release 说明 |
| [v0.1.16](https://github.com/sxxpqp/opskit/releases/tag/v0.1.16) | 新版本已发布，详细变化见对应 Release 说明 |
| [v0.1.15](https://github.com/sxxpqp/opskit/releases/tag/v0.1.15) | MySQL／Redis／MinIO 的 Docker/SSH 与 KubeBlocks 部署；环境诊断、统一 JSON、S3 内容校验、备份保留与离线归档；组件缓存、OpenEBS 和 MySQL 备份 |
| [v0.1.13](https://github.com/sxxpqp/opskit/releases/tag/v0.1.13) | Kubernetes 组件自动配套、前置依赖自动安装、sudo 复用 SSH 密码、同版本 kubectl 复用、CoreDNS 路径修复、Calico 备用源、502/503/504 重试及 Go 阿里云下载源 |
| [v0.1.12](https://github.com/sxxpqp/opskit/releases/tag/v0.1.12) | 历史发布详情见 Release 说明 |
| [v0.1.11](https://github.com/sxxpqp/opskit/releases/tag/v0.1.11) | 历史发布详情见 Release 说明 |

新标签只有在发布流水线通过后才作为正式 Release 提供下载。下载配置见 [downloads.json](downloads.json)，代理说明见[Nexus 下载指南](docs/downloads.md)。

## 本地开发与参与

Go 版本以 [go.mod](go.mod) 为准：

```sh
go build -o opskit ./cmd/opskit
go test ./...
go test -race ./...
go vet ./...
```

创建并推送新的 `v*` 标签后由流水线执行测试、构建和发布；本地创建 tag 不会触发发布，已有标签不应重复覆盖。CI 的平台范围和具体流程以[工作流目录](.github/workflows)为准。

欢迎[报告问题](https://github.com/sxxpqp/opskit/issues/new/choose)或提交 PR；请附系统、架构、版本与复现步骤，并移除密码、密钥和业务数据。开发约定见[贡献指南](CONTRIBUTING.md)。