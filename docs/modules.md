# 方案和模块规范

[首页](../README.md) · [English](modules.en.md) · [部署手册](deployment.md) · [方案 Schema](../schemas/plan.schema.json) · [描述文件 Schema](../schemas/module.schema.json)

RCU 使用两个 `rcu/v1` 文档。**产品描述**指定可信的发行来源、程序入口和可调字段，由本机操作者注册。**部署方案**只引用已信任的角色、实例和设置。两种文档均为 UTF-8 JSON，单份上限 1 MiB。Schema 可供编辑器提示，最终约束由目标 CORE 检查。

## 部署方案

```json
{
  "apiVersion": "rcu/v1",
  "modules": [
    {
      "id": "office",
      "module": "rcproxy",
      "enabled": true,
      "restart": "on-failure",
      "settings": { "mode": "local", "port": "8787", "nodePort": "9443" }
    },
    {
      "id": "edge",
      "module": "rcproxy-node",
      "enabled": false,
      "requires": ["office"]
    }
  ]
}
```

- `module` 是角色 ID。`id` 是同一台主机上唯一的实例名，省略时取角色 ID。使用 1–40 个小写字母、数字和连字符，以字母开头。保留设备名和 `constructor`、`prototype` 不可用。一个工作目录最多 64 个实例。
- `version` 可固定为 `vX.Y.Z`。首次安装要与当前目录版本匹配，已安装的实例也可保留自己的版本。不指定版本时按目录选择。`rcu export` 输出固定版本的完整配置。跨主机复用前检查平台和版本。
- `enabled` 决定现在和下次启动 CORE 时是否启动实例，默认为 `false`。`restart` 为 `on-failure` 或 `never`。`requires` 是同机实例 ID 数组。必须无环，启用实例所需的依赖也必须启用。依赖只影响启动顺序与故障恢复，不负责分发密钥或配置网络。
- `settings` 的值都是字符串。方案会替换所列实例的配置，省略字段按默认值处理。想保留其他字段时用 `rcu configure office port=8788`。`rcu configure edge --requires office` 设定依赖，传入空的 `--requires=` 可清空依赖。
- 方案没有删除指令。未列出的实例保留，显式执行 `rcu remove ID` 才会卸载。删除前先解除依赖关系。卸载后重用同一 ID 只允许对应角色，实例目录内的原生数据会继续使用。

先用 `rcu plan FILE --json` 查看解析后的版本、默认值、启停状态、操作和连带重启的依赖方。`rcu apply FILE` 应用方案。重复应用相同的完整方案不会重启未变化的进程。`rcu plan -` 和 `rcu apply -` 可读标准输入。方案不会执行用户指定的 shell，也不会复制实例数据。

## 多主机方案

[`profiles/hosts.json`](../profiles/hosts.json) 使用顶层 `hosts` 替换 `modules`。每一项给出 `host` 和该机的 `modules`，`host` 为 `local` 或已登记的 SSH 别名。预览返回的 `revision` 用于拒绝过时的修改。每份方案支持 1–16 个不同目标，合计最多 128 个实例，每台仍受 64 个实例上限约束。主机之间不能互相声明进程依赖。只允许从本地 CORE 发起一次转发，禁止级联转发。见[执行顺序与恢复](deployment.md)。

## 新产品接入

1. 产品以独立进程运行，前台常驻，读写工作目录，程序目录保持只读。为每个平台构建独立发行文件。避免自行启动守护进程或替换程序。
2. 用 `rcu scaffold` 从本地发行文件生成描述草稿。下例中的产品名、仓库、版本、角色、文件和入口应替换为实际值。裸可执行文件可以省略入口参数。
3. 补充中英文名称、描述、设置和其他平台。核对源码与发行来源，执行 `rcu validate rcu.json`。注册表示信任该程序以 CORE 所在账号运行，模块没有独立的安全沙箱。
4. 在干净的测试目录中安装，验证启动、停止、升级和卸载后的数据保留。确认后把 `rcu.json` 放在产品仓库根目录，README 写明角色、平台、原生文件、独立使用方法并链接回 [RCU](https://github.com/RulerCor/RCU)。

```sh
rcu scaffold Demo example/Demo v1.0.0 demo packages/demo.tar.gz bin/demo --platform linux-amd64 > rcu.json
rcu validate rcu.json
rcu register rcu.json
rcu up --offline --packages packages
rcu install demo
rcu start demo
rcu verify demo
rcu stop demo
rcu remove demo
rcu unregister Demo
rcu down
```

`scaffold` 只解包检查入口，不运行模块。`validate` 检查结构、角色和版本冲突，不验证发布者身份。`register` 仅限目标机本地 CLI，会通知运行中的 CORE 热加载。`unregister` 撤下外部产品描述，已装实例仍可管理。手工更改本地目录后可用 `rcu reload`。安装前务必核对可信发行页的摘要。

## 描述字段

参考仓库内的 [RCFRP](../internal/rcu/catalog/rcfrp.json)、[RCPROXY](../internal/rcu/catalog/rcproxy.json)、[RCRemote](../internal/rcu/catalog/rcremote.json) 描述。自定义产品使用 `driver: "process"`，内置专用驱动由 CORE 维护。

| 字段 | 约束 |
| --- | --- |
| `product`、`repository`、`version` | 唯一产品名、GitHub 的 `owner/repo` 和稳定标签 `vX.Y.Z` |
| `roles[]` | 1–32 个角色，`id` 跨产品唯一。`title`、`description` 和对应的 `titleEn`、`descriptionEn` 在控制台展示 |
| `files[]` | 启动前必须在实例目录存在的普通文件，相对路径使用正斜杠 |
| `fields[]` | 最多 32 个设置。`key`、`label`、`labelEn`、`kind`、`default`，按类型提供 `options` 或 `min`、`max` |
| `args[]` | 最多 64 个固定参数。`{key}` 替换成对应的设置值，每个元素作为独立参数传给程序 |
| `packages` | 键为 `windows-amd64`、`windows-arm64`、`linux-amd64`、`linux-arm64`、`linux-arm`、`darwin-amd64`、`darwin-arm64`。`linux-arm` 对应 ARMv7 |
| `file`、`size`、`sha256`、`entry` | 发行资产文件名、精确字节数、小写十六进制 SHA-256、包内可执行文件的相对路径。裸程序的入口与文件名相同 |

以下片段可放入一个支持相应参数的 `process` 角色。

```json
{
  "files": ["service.json"],
  "fields": [
    {"key":"port","label":"端口","labelEn":"Port","kind":"port","default":"8080"},
    {"key":"level","label":"日志","labelEn":"Log level","kind":"choice","default":"info","options":["info","warn"]}
  ],
  "args": ["--config", "service.json", "--listen", "127.0.0.1:{port}", "--level", "{level}"]
}
```

`port` 允许 1024–65535，`number` 使用包含上下界的整数范围，`choice` 取给定选项。`host` 为域名或非组播、非未指定的 IPv4，`account` 为正整数数字 ID，`oauth` 为字母和数字组成的应用 ID。需要保密的密钥或令牌必须单独保存在受保护的原生文件中，不能作为字段或命令行参数。通用进程只检查存活状态，专用驱动可另外检查端口及 HTTP。

发行包可为 ZIP、tar.gz 或裸程序，单个包最多 512 MiB，解包总量最多 1 GiB，最多 4096 项。拒绝路径穿越、链接、特殊文件和重复名称。只授予入口程序执行权限。请使用单独的程序文件或自包含的包。

## 维护版本

发布者先生成并发布稳定的程序包，随后在仓库根目录更新 `rcu.json`。不要让包包含一份记录该包自身摘要的描述。更新时保留产品、仓库和已定义角色的驱动，递增版本号。禁止重写同版本的摘要或静默降级。

内置项目可运行 `rcu refresh` 读取最新稳定标签，再用 `rcu manifest RCFRP > rcu.json` 导出当前受信任描述。外部产品请生成并注册新版本。目录升级不会自动替换现有程序。运行 `rcu upgrade ID` 时才会切换，失败时检查 `rcu events` 与本机日志。
