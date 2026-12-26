# RCU

[English](README.en.md) · [下载 RCU](https://github.com/RulerCor/RCU/releases/latest) · [部署手册](docs/deployment.md) · [接入新模块](docs/modules.md) · [更新记录](CHANGELOG.md)

RCU CORE 集中部署 [RCFRP](https://github.com/RulerCor/RCFRP)、[RCPROXY](https://github.com/RulerCor/RCPROXY) 和 [RCRemote](https://github.com/Computerization/RCRemote)。在一台服务器运行 CORE，其余服务器运行 RCU 节点并主动通过 HTTPS 连接。CORE 所在机器和普通节点都可以运行目录中适合本机平台的服务。通过一份部署方案，可以给每台机器分配不同角色、版本、配置和启用状态。三个项目的新服务端模块均由 RCU CORE 启动。RCFRP 发布客户端和 RCRemote 桌面客户端按各自的客户端流程运行。

组织管理员可以从 RCU CORE 签发一个组织码，成员可在 RCFRP 和 RCRemote 中使用同一码接入并完成各自的授权。[发布组织码](docs/deployment.md#发布组织码)

- **按需装卸。** CORE 只获取所选平台和角色需要的文件。模块独立运行，调整一个实例时只重启受影响的进程。
- **即时切换职务。** 每台 RCU 使用同一个服务程序。打开本机管理台的「职务」，选择 CORE 或普通节点并应用，已运行的模块会继续运行。
- **保留实例数据。** 每个实例单独保存配置、密钥和业务数据。卸载会移除托管程序，保留数据目录。可回滚到上一次部署的版本和运行配置。
- **重复部署。** 管理台和 CLI 共用 `rcu/v1` 方案。可以导入、预览、导出，或在联网电脑上准备离线包。
- **可扩展。** 新产品可以通过本机注册描述文件接入，无需重启 CORE。方案不接受任意命令。

## 第一次使用

从 [Releases](https://github.com/RulerCor/RCU/releases/latest) 下载目标平台的压缩包，用同页的 `SHA256SUMS` 核对后解压。Windows x64 可以双击 `rcu.exe`，保持启动窗口打开。管理台会在默认浏览器中打开。首次启动不会安装模块或接管已有服务。

1. 在「模块」选择一个角色。可以先试用 RCPROXY 的「代理管理服务」。
2. 点击「安装模块」，确认端口可用后点击「启动」。本机模式只在回环地址监听。
3. 点击「打开管理台」。登录时选择实例数据目录内的 `local/admin.key`。请保管好这份密钥。
4. 需要多项服务时，进入「部署」，勾选角色或导入 [JSON 方案](profiles/)。确认版本、启停状态和受影响的实例后应用。

也可以用命令行启动后台 CORE。下文假设 `rcu` 已加入 PATH。在解压目录中，PowerShell 使用 `.\rcu.exe`，Linux 和 macOS 使用 `./rcu`。

```sh
rcu up
rcu open
rcu catalog
rcu plan profiles/local.json
rcu apply profiles/local.json
rcu status
```

上面的本机示例会启动一个名为 `proxy-local` 的实例。`rcu stop proxy-local` 会停用它，`rcu remove proxy-local` 会移除托管文件。`rcu down` 关闭 CORE 及其托管的进程，下次 `rcu up` 会恢复仍处于启用状态的实例。

## 角色与平台

RCU 发布 Windows x64 / ARM64、Linux x64 / ARM64 / ARMv7、macOS Intel / Apple Silicon 版本。管理台根据**目标主机**的架构显示可用角色。下表对应随 RCU 提供的目录。

| 项目 | 模块 ID | 平台 | 启动前准备 |
| --- | --- | --- | --- |
| [RCFRP](https://github.com/RulerCor/RCFRP) | `rcfrp` | Windows x64、Linux x64 / ARM64 | 发布客户端。Windows 可从托盘导入邀请 |
| [RCFRP](https://github.com/RulerCor/RCFRP) | `rcfrp-org` | Linux x64 / ARM64 | 组织分配的 `node.json` |
| [RCFRP](https://github.com/RulerCor/RCFRP) | `rcfrp-relay` | Linux x64 / ARM64 | `frps.toml` 和它引用的证书等文件 |
| [RCPROXY](https://github.com/RulerCor/RCPROXY) | `rcproxy` | Windows、Linux、macOS 的 x64 / ARM64 | 本机模式自动初始化，也可使用原生数据目录 |
| [RCPROXY](https://github.com/RulerCor/RCPROXY) | `rcproxy-node` | Windows、Linux、macOS 的 x64 / ARM64 | 管理端签发的 `node.json` |
| [RCRemote](https://github.com/Computerization/RCRemote) | `rcremote` | Windows x64、Linux x64、macOS ARM64 | Windows 使用官方 Setup，其他平台需要图形桌面 |
| [RCRemote](https://github.com/Computerization/RCRemote) | `rcremote-hub` | Windows x64、Linux x64 | OAuth 应用 ID 与管理员数字 ID，或原生 `hub.json` |
| [RCRemote](https://github.com/Computerization/RCRemote) | `rcremote-relay` | Windows x64、Linux x64 / ARM64 / ARMv7 | 对外主机名或 IPv4、UDP 端口 |

Windows 上的 RCRemote 桌面版由官方机器级安装程序管理。RCU 校验并准备 Setup，由用户在本机明确启动和确认。删除安装包不会卸载系统客户端。原生配置中的外部地址、防火墙、账号授权和数据迁移仍由管理员负责。

## 部署入口

- [中央 CORE 与普通节点](docs/deployment.md#中央-core-与普通节点) 介绍 HTTPS 接入、开机运行和从一处管理多台服务器。
- [方案和模块规范](docs/modules.md) 介绍版本固定、依赖、字段、发行包和扩展开发。
- [Windows x64 方案](profiles/windows.json) 和 [Linux x64 方案](profiles/linux.json) 把常用角色安装为停用状态。已有同名实例会按方案调整，请先预览。
- [多主机方案](profiles/hosts.json) 可在一次预览中分别给本机和已登记的普通节点或 SSH 主机分配不同角色。先替换示例主机别名。
- [构建与打包](docs/build.md) 包含测试命令和发行包说明。

## 许可

RCU 原创代码和文档适用 [MITNC 1.0](LICENSE)，商业用途需另行取得许可。依赖和字体保留[各自的许可](THIRD_PARTY.md)。模块发行包由各项目分别发布，使用时请遵守对应项目的许可。
