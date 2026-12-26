# 更新记录 / Changelog

## v0.2.3

- 通过同一个 RCU 组织码接入 RCFRP 和 RCRemote。CORE 在 HTTPS 入口按产品返回原生邀请，成员按现有流程完成登录和授权。
- 更新各产品的邀请时保留组织码。管理员可以在 CORE 查看或更换组织码。

## v0.2.2

- 每台 RCU 服务可在本机管理台或 CLI 即时切换为 CORE 或普通节点。切换保留运行中的模块、实例数据和两种职务的配置。
- Every RCU server can switch live between CORE and node using its local console or CLI. Running modules, instance data and both role configurations are retained.

## v0.2.1

- 默认目录提供由 RCU 启动的 RCFRP v0.10.1、RCPROXY v0.2.0 和 RCRemote v1.9.8 服务端模块。
- The bundled catalog provides RCFRP v0.10.1, RCPROXY v0.2.0 and RCRemote v1.9.8 server modules for RCU-managed startup.

## v0.2.0

- 支持中央 RCU CORE 和主动连接的普通节点。CORE 与节点都可以从同一份方案安装、配置和启动服务。
- The central RCU CORE accepts outbound connections from enrolled nodes. One plan can install, configure and start services on the CORE host and its nodes.
- 普通节点的模块变更由中央 CORE 下发。支持随节点凭据分发私有 CA 的公有证书。
- Ordinary nodes accept module changes from their central CORE. Node credentials can include a private CA’s public certificate.
- 支持在 RCU 启动时校验一次性许可的新模块包。
- New module packages can verify a one-time launch grant from RCU.

## v0.1.0

- RCU CORE 提供一个中英文管理台和 CLI，按平台管理 RCFRP、RCPROXY 与 RCRemote 的 8 种角色。
- 支持实例启停、配置、依赖顺序、故障重试、文件校验、修复、卸载保留数据及上一次部署回滚。
- 支持 JSON 方案预览、离线打包、本地描述文件热加载和通过 OpenSSH 按主机分组部署。
- Windows 的 RCRemote 桌面版经官方机器级 Setup 安装，需在目标机上确认。

- RCU CORE provides a bilingual console and CLI for eight roles across RCFRP, RCPROXY and RCRemote, filtered by platform.
- Manage instance settings and dependencies, retry failed processes, verify and repair files, retain data on removal and roll back one deployment.
- Preview JSON plans, prepare offline bundles, load local descriptors at runtime and deploy grouped plans to authorized hosts through OpenSSH.
- Windows RCRemote desktop installation requires local confirmation in the official machine Setup.
