# 部署与运维

[返回首页](../README.md) · [English](deployment.en.md) · [方案和模块](modules.md)

## 启动 CORE

解压对应平台的 RCU。使用专用的普通用户账号运行，桌面模块需在图形会话中启动。以下命令假设程序已经位于 PATH。中央 CORE 与普通节点的启动方法见下文。Windows 可在 PowerShell 中用 `.\rcu.exe` 替代 `rcu`。

| 命令 | 效果 |
| --- | --- |
| `rcu` | 前台启动并打开管理台。此数据目录已有 CORE 时直接打开管理台 |
| `rcu up` | 后台启动并显示状态。`rcu up profiles/windows.json` 会接着应用方案 |
| `rcu serve` | 前台运行，适合服务管理器。加 `--browser` 自动打开管理台 |
| `rcu open` | 在本机浏览器里登录 |
| `rcu link` | 输出一次性本机登录链接，60 秒有效。请勿转发或记入日志 |
| `rcu down` | 按依赖倒序关闭托管进程并退出 CORE。再次启动时恢复启用状态 |
| `rcu help` | 查看命令和参数 |

管理台只监听 `127.0.0.1:17880`。端口被占用时可使用 `rcu up --port 0` 自动分配端口。浏览器登录会话保留在当前标签页中，最长 12 小时。CORE 重启后使用 `rcu open` 重新登录。不要把本地控制接口代理到公网。

默认工作目录在 Windows 为 `%LOCALAPPDATA%\RCU`，Linux 为 `$XDG_CONFIG_HOME/rcu` 或 `~/.config/rcu`，macOS 为 `~/Library/Application Support/rcu`。用 `RCU_HOME` 或每次加 `--home DIR` 选择独立目录。首次使用须指定空目录，Windows 使用支持 ACL 的本地磁盘，Unix 权限为 `0700`。同一目录只允许一个 CORE。`--port`、`--packages` 和 `--offline` 是启动选项，变更时先停再启动。

| 目录或文件 | 用途 |
| --- | --- |
| `apps/<id>/<sha256>/` | 受校验的发行文件，请勿手工替换 |
| `data/<id>/` | 运行目录、原生配置、密钥及业务数据。请保留 `.rcu-module` 归属标记 |
| `packages/` | 本机离线发行包，可按 `vX.Y.Z/文件名` 存放同名不同版本 |
| `cache/` | 按 SHA-256 缓存的发行包。离线修复和回滚会复用 |
| `catalog/` | 本机注册和刷新得到的描述文件 |
| `state.json` | 当前及前一次部署状态。请勿在运行时编辑 |
| `role.json` | 通过管理台或 `rcu role` 保存的职务与配置，含节点登记凭据 |
| `logs/` | CORE 后台日志 `core.log` 和实例输出。实例日志保留当前文件和上一个约 2 MiB 的文件 |
| `connection.json` | 运行中的本地接口地址及凭据。请勿分享 |

## 按角色安装

RCFRP v0.10.1、RCPROXY v0.2.0 和 RCRemote v1.9.8 起，服务端程序由 RCU CORE 或已注册的普通节点启动。更新时从中央 CORE 选择目标主机，先执行 `rcu --host edge-one refresh`，再执行 `rcu --host edge-one upgrade ID`。更新 CORE 本机的实例时省略 `--host`。迁移旧服务时，先保留原生配置与数据并停用旧启动项和更新任务。

`rcu catalog` 显示当前平台可用的角色。`install` 默认停用，`start` 会立即启动并记住启用状态，`stop` 会停用。`restart` 会启动已停用的实例。`configure` 仅合并给出的设置，运行中实例的参数变化会触发重启。

### RCFRP

```sh
rcu install rcfrp
rcu start rcfrp
```

发布客户端占用 `127.0.0.1:17890`，同机只能有一个进程使用此端口。Windows 可用 `rcu show rcfrp` 打开原生窗口，从托盘导入邀请。CORE 在实例目录中固定客户端更新策略，避免运行中的程序自我替换。请保留 `rcfrp-update.json` 的 `Mode` 为 `fixed`。

Linux 上用 `rcu install rcfrp-org` 安装组织节点，按[组织部署指南](https://github.com/RulerCor/RCFRP/blob/main/docs/organization.md)把分配给该节点的 `node.json` 和配套文件放到实例目录，再执行 `rcu start rcfrp-org`。独立中继使用 `rcfrp-relay`，准备 [`frps.toml` 和证书](https://github.com/RulerCor/RCFRP/blob/main/docs/deployment.md)。不要同时让 systemd 和 CORE 管理同一实例。

### RCPROXY

```sh
rcu install rcproxy --as office port=8787 nodePort=9443
rcu start office
rcu configure office port=8788
rcu status
```

本机模式只监听回环地址。首次启动生成 `local/`，用 `local/admin.key` 登录实例管理台。管理端口可以调整，内置节点的端口在首次初始化后固定。另一组节点端口请新建实例并使用不同的管理端口。同名重装时，CORE 会从保留的本机配置读取节点端口。明确指定不同的节点端口会被拒绝。

已有组织可用 `rcu install rcproxy --as org mode=native`，将**停机备份的完整副本**放入 `data/org/data/`，至少需有 `hub.json`、`admin.key` 和 `organization.db`。独立节点用 `rcu install rcproxy-node --as edge`，将签发的 `node.json` 放入 `data/edge/`，再执行 `rcu start edge`。检查域名、证书和实际监听范围。参阅 [RCPROXY 部署](https://github.com/RulerCor/RCPROXY/blob/main/docs/deployment.md)。

### RCRemote

- **桌面客户端**。`rcu install rcremote` 在 Windows x64 仅准备官方机器级安装包。`rcu setup rcremote` 在本机启动安装程序，按系统提示确认。`rcu desktop` 打开已登记的客户端，`rcu system-apps` 打开 Windows 应用管理。`rcu remove rcremote` 只删除所准备的安装包。Linux x64 和 macOS ARM64 使用 `rcu start rcremote`，需要图形会话及对应平台权限。
- **组织服务**。安装 `rcremote-hub` 后，在管理台填写已启用 Device Flow 的 GitHub OAuth 应用 Client ID 和管理员数字 ID。无需填写 OAuth 客户端密钥。本机模式默认端口 `9800`，单会话带宽 `30` Mbps。首次启动在 `keys/` 生成管理与加入密钥，在 `state/` 存放数据库。`rcremote-local.json` 由 CORE 生成。组织接入、外部中继或自定义授权请切换到 `mode=native`，在实例目录准备独立的 [`hub.json` 和配套文件](https://github.com/Computerization/RCRemote/tree/main/RCRemote/bins/hub)。
- **中继**。安装 `rcremote-relay` 后设置 `host` 为目标主机对外通告的域名或 IPv4，无协议和端口。`port` 默认 `9100`，`rooms` 默认 `64`。`managed=personal` 为独立中继，`managed=managed` 为组织托管中继。启动会对外监听 UDP。请确认网络策略并保护实例目录内的 `relay.key`。对接组织服务时按原项目流程在安全通道内配置同一密钥。CORE 不会自动更改防火墙或转发密钥。

`rcu folder ID` 在本机打开数据目录。远程主机可在 `rcu status --json` 中查看路径。每种角色的原生权限、准入、证书和用户授权仍由对应项目管理。

## 部署、更新与恢复

```sh
rcu plan profiles/linux.json
rcu apply profiles/linux.json
rcu export > saved.json
rcu events
rcu verify
rcu refresh
rcu status --json
```

- 示例 `profiles/linux.json` 面向 Linux x64。CLI 的 `plan` 和管理台预览会检查模块、版本、依赖、设置、已知端口和必需文件。实际下载、校验、原生检查与进程就绪检测在应用时进行。可用 `rcu cancel` 取消正在执行的部署。
- 单机方案通过顶层 `modules` 指定实例，多主机方案使用 `hosts` 分组。同名实例按方案的完整设置调整，省略的字段取默认值，未列出的实例保留。更新依赖也可能重启依赖方。导出的方案含 ID、版本和非密钥设置，不包含产品数据库、账号凭据或外部配置。导出文件仍可能含主机名、管理员 ID 等信息，请妥善保管。使用支持 UTF-8 的终端保存。
- `rcu refresh` 只检查内置项目在 GitHub 上的最新稳定版，要求所有已知平台有匹配的文件和 SHA-256。检查成功后使用 `rcu upgrade ID` 单独升级。升级 Windows Setup 仅更新下载的文件。部署前先备份数据，并为重启留出时间。
- `rcu verify ID` 会检查托管文件。异常时先停用，再用 `rcu repair ID` 恢复受校验的文件。`rcu logs ID` 在目标机本地读取最多 64 KiB 实例输出，可能含敏感信息。控制台只展示操作事件。
- 已知 HTTP 服务会检查回环就绪接口，其他角色检查进程存活。两者均不能证明真实业务链路可用。异常退出默认有限重试三次，正常退出不重试。`--restart never` 关闭异常重试。依赖未恢复时，依赖方会等待。
- 核心程序先准备全部变更的发行文件。切换时按依赖顺序启动，失败会尝试恢复旧进程并记录结果。`rcu rollback` 恢复上一次变更前的版本、设置和启用状态。回滚不恢复数据库、密钥、外部文件或系统安装，数据库迁移前请做独立备份。旧发行文件需在缓存、离线目录或上游发行页可用。

## 离线部署

在联网电脑上为目标平台选择模块。省略模块列表可获取该平台目录里的全部角色。输出目录必须是新目录。

```sh
rcu bundle offline-linux rcfrp-org rcproxy rcremote-relay --platform linux-amd64
```

将输出目录和目标平台的 RCU 一起复制到目标机，核对来自可信来源的 `SHA256SUMS`。Linux 可在离线包目录内执行 `sha256sum -c SHA256SUMS`。若目标 CORE 已内置相同版本，可直接使用方案。目录版本较新或存在扩展产品时，先检查并逐一注册受信任的描述文件。

```sh
rcu validate catalog/rcfrp.json
rcu register catalog/rcfrp.json
rcu up --offline --packages packages
rcu plan plan.json
rcu apply plan.json
rcu verify
```

离线包只保存所选发行文件、所属产品的完整描述、按版本固定的停用方案和校验和。`--offline` 禁止 CORE 在线下载与刷新版本。模块本身的网络行为由各自的配置决定。`--packages` 也可用 `RCU_PACKAGES` 设置。

## 中央 CORE 与普通节点

本节需要 RCU v0.2.0 或更新版本。

在一台服务器运行中央 CORE，其余服务器运行普通节点。同一个 RCU 可执行文件支持两种角色。节点主动连接 CORE，只有中央服务器需要开放节点管理端口。管理台继续绑定回环地址。

### 切换本机职务

从 v0.2.2 起，在目标服务器执行 `rcu open`，打开「职务」，选择 **CORE** 或 **普通节点**，再点击「应用职务」。首次开启 CORE 的节点入口时填写 HTTPS 监听地址、证书和私钥路径。首次加入其他 CORE 时导入该 CORE 签发的节点登记文件。两种职务的配置都会保存，下次切换可直接复用。

```sh
rcu role
rcu role core --node-listen 0.0.0.0:17881 --tls-cert /path/fullchain.pem --tls-key /path/privkey.pem
rcu role node --node-config /path/edge-one.json
rcu role core
```

配置即时生效。运行中的模块和本地管理台连接会继续工作。保存过职务后，服务重启也会读取 `role.json`，旧启动参数只用于尚未保存职务的安装。CORE 改为普通节点时，原来连到这台机器的节点会失去管理连接。要让它们加入另一个 CORE，请在那里签发各自的登记文件，再在对应节点应用。

### 启动中央 CORE

准备固定地址和与它匹配的 HTTPS 证书。所有节点必须信任证书的颁发机构。使用内部 CA 时，可在签发凭据时加 `--node-ca /path/ca.pem`，将公有 CA 证书写入节点凭据文件。v0.2.2 起，更换证书文件后可以重新应用 CORE 职务以重新载入证书。

```sh
rcu serve --node-listen 0.0.0.0:17881 --tls-cert /path/fullchain.pem --tls-key /path/privkey.pem
```

管理电脑可用 `ssh -L 17880:127.0.0.1:17880 user@rcu.example.com` 转发管理台。在中央服务器执行 `rcu link`，用管理电脑打开输出的一次性地址。

### 发布组织码

RCU 组织码用于成员接入 RCFRP 和 RCRemote。在 CORE 上，以运行 RCU 的账号准备一个权限受限的 JSON 文件，并填写稳定的公共 HTTPS 地址。

```json
{
  "origin": "https://rcu.example.org",
  "rcfrp": {"Schema": 1, "Name": "Studio", "Nodes": []},
  "rcremote": "RCR-ORG-..."
}
```

`rcfrp` 使用公开 `.rcorg` 的完整内容，`rcremote` 使用组织管理员签发的原生接入码。将 `/rcu/organization/v1/*` 与 `/rcu/node/v1/*` 转发给同一个 RCU HTTPS 监听器，保留 Authorization 请求头。

```sh
rcu organization set organization-input.json
rcu organization code
```

把生成的 `RCU-ORG1-` 组织码私下发给成员。成员在两款客户端内填入同一码，并按产品提示完成 GitHub 登录和组织授权。保持 HTTPS 地址不变时，可以重新执行 `set` 更新邀请，已有组织码继续有效。`rcu organization rotate` 会立即撤销旧码。产品邀请和账号会话由各产品的管理员管理。备份 RCU 工作目录中的 `organization.json` 可以保留组织码。

### 接入普通节点

在中央服务器使用运行 CORE 的用户和数据目录，为每台节点签发一份独立凭据。

```sh
umask 077
rcu enroll edge-one https://rcu.example.com:17881 > edge-one.json
```

通过受保护的通道把文件传到目标机，由 RCU 服务账号保管。Linux 将凭据文件权限设为 `0600`。持有该文件即可作为此节点连接 CORE。

```sh
rcu serve --node-config /path/edge-one.json
```

可以沿用目标机已有的 RCU 工作目录。先停止使用该目录的旧进程，再以新启动参数运行。已启用的 RCU 模块按保存的状态恢复。CORE 和节点均可用 `rcu up` 加相同参数后台运行，或用下方 systemd 服务配置开机启动。

普通节点的安装、配置、启停、卸载及升级由中央 CORE 下发。节点本地保留状态查询、计划预览、文件校验和配置目录入口。中央 CORE 断开时，普通节点会继续运行已经部署的实例。

在中央 CORE 执行 `rcu status` 查看各节点在线状态。使用 `rcu --host edge-one status` 查看目标的平台、目录和实例。撤销凭据执行 `rcu unenroll edge-one`。移除管理授权后，已启动的业务继续由该机器本地管理。

### 在两种主机上部署

把 [多主机样例](../profiles/hosts.json) 中的 `local` 用于 CORE 所在机器，其他名称换成已登记的节点名。给每台机器分配对应角色。方案中 `enabled: true` 会在部署成功后启动实例，并记住启用状态。

```sh
rcu plan profiles/hosts.json
rcu apply profiles/hosts.json
rcu --host edge-one verify
```

每个目标按本机平台下载和校验发行包，也可以读取本地离线包。需要 RCFRP 或 RCPROXY 节点身份、原生证书或组织配置的角色，可以先以停用状态安装，按对应角色说明在目标放好文件，再应用启用方案。Windows 的 RCRemote 桌面 Setup 仍需在目标机确认。自定义模块描述需在每台会运行该模块的机器上注册。

普通节点断线后会自动重连，业务实例由节点本地管理。连接中断时，已发出的操作可能已经在目标机执行。恢复连接后先核对目标状态，再预览下一次变更。CORE 不会重发已交付的任务。

## 通过 SSH 管理主机

目标机安装 RCU 并启动 CORE，使登录账号能在非交互 SSH 中直接执行 `rcu bridge`。确保远端命令使用相同用户和工作目录。建议使用默认数据目录。先在本机 OpenSSH 中配置别名、核对并保存目标主机公钥，确认可以无交互登录。别名用小写字母开头，仅含小写字母、数字和连字符。

```sh
rcu hosts add edge-one
rcu --host edge-one status
rcu --host edge-one plan profiles/linux.json
rcu --host edge-one apply profiles/linux.json
rcu hosts remove edge-one
```

本地 CORE 通过 OpenSSH 向已登记的别名转发管理请求。右上角主机选择器和 CLI 共用列表。默认读取用户 SSH 配置，也可在 RCU 工作目录内提供独立的 `ssh_config`。连接强制校验主机公钥，停用代理转发和端口转发。远程模块从目标机的目录或网络获取发行包。描述注册、安装器、桌面窗口、目录打开、原始日志及 CORE 的启停需在目标机操作。删除别名只移除管理入口。

### 一次分配多台主机

在「CORE 本机 → 部署」里，点击已登记节点或 SSH 主机旁的「选择模块」。CORE 会读取该机的可用角色，排除已安装的模块。分别勾选本机和远程主机的角色，再点「预览部署」。这种方式默认安装为停用状态。配置变化后可点「刷新模块」重新读取。

若要同时指定实例名、设置、依赖和启用状态，先将 [多主机样例](../profiles/hosts.json) 中的 `edge-one` 换成已登记的节点名或 SSH 别名。选择管理台右上角的「CORE 本机」或「本机」，在「部署」中导入该文件，或在本机逐步执行以下命令。不要同时加 `--host`。

```sh
rcu plan profiles/hosts.json
rcu apply profiles/hosts.json
rcu --host edge-one status
```

CORE 先预检所有主机，固定每台的目录版本和部署修订号。任何预检失败都不会开始应用。预检成功后，按文件顺序逐台下载、安装并切换。每台机器独立提交。中途失败会停止后续目标，并列出已完成的主机。连接中断后先确认目标机的实际状态。需要撤销时，核对每台的上一份部署并分别执行 `rcu rollback` 或 `rcu --host edge-one rollback`。请勿把同一工作目录登记成多个目标。

## Linux 用户服务

按需安装 [systemd 用户服务示例](../deploy/rcu.service)。把可执行文件放在 `~/.local/bin/rcu`，确保非交互 SSH 也能找到它。该示例适合后台服务角色。

```sh
mkdir -p ~/.local/bin ~/.config/systemd/user
install -m 755 ./rcu ~/.local/bin/rcu
install -m 644 deploy/rcu.service ~/.config/systemd/user/rcu.service
systemctl --user daemon-reload
systemctl --user enable --now rcu.service
systemctl --user status rcu.service
```

先停掉同一目录的前台或后台 CORE。改用 systemd 后，用 `systemctl --user stop rcu.service` 关闭。需要让服务在服务器开机后自动运行时，由管理员为该账号启用 linger，例如 `sudo loginctl enable-linger rcu`。可用 `systemctl --user edit rcu.service` 配置中央 CORE 或普通节点的启动参数。覆盖 `ExecStart` 时先写空的 `ExecStart=`，再写包含运行路径和角色参数的完整命令。
