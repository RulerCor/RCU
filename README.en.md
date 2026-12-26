# RCU

[简体中文](README.md) · [Download RCU](https://github.com/RulerCor/RCU/releases/latest) · [Deployment](docs/deployment.en.md) · [Module development](docs/modules.en.md) · [Changelog](CHANGELOG.md)

RCU CORE manages [RCFRP](https://github.com/RulerCor/RCFRP), [RCPROXY](https://github.com/RulerCor/RCPROXY) and [RCRemote](https://github.com/Computerization/RCRemote) from one console. Run CORE on one server and connect ordinary RCU nodes on other servers over HTTPS. One plan can install, configure and start the roles available on the CORE host and on each node. New server modules for all three projects start through RCU CORE. The RCFRP publisher and RCRemote desktop client follow their own client installation flows.

Organization administrators can issue one code from RCU CORE. Members can use it in RCFRP and RCRemote and complete each product’s approval process. [Publish a shared organization code](docs/deployment.en.md#publish-a-shared-organization-code)

- **Install what you need.** CORE retrieves the files for the selected roles and platform. Modules run in separate processes. Only affected instances restart when settings change.
- **Switch server roles live.** Every server runs the same RCU service. Open **Role** in its local console and apply CORE or node mode while installed modules keep running.
- **Keep your data.** Each instance has its own working directory. Removal retains configuration, keys and application data. Rollback restores the previous deployment's program versions and runtime settings.
- **Repeat a deployment.** The console and CLI share `rcu/v1` plans. Import, preview and export plans, or prepare a bundle on a connected computer for offline use.
- **Add new products.** Register a trusted local descriptor while CORE runs. Deployment plans cannot supply arbitrary commands.

## Get started

Download an archive for your platform from [Releases](https://github.com/RulerCor/RCU/releases/latest), check it against `SHA256SUMS` and extract it. On Windows x64, double-click `rcu.exe` and keep its window open. The console opens in the default browser. First launch leaves existing services alone and installs no modules.

1. In **Modules**, select a role. The RCPROXY **Proxy Hub** is a good first example.
2. Click **Install module**, check the ports and click **Start**. Local mode binds only to loopback.
3. Click **Open console**. Sign in with `local/admin.key` from the instance's data directory. Keep this key private.
4. For several roles, open **Deploy**. Select modules or import a [JSON plan](profiles/). Check the versions, enablement and affected instances before applying it.

Alternatively, start CORE in the background from a terminal. Commands assume `rcu` is on PATH. From the extracted directory, use `.\rcu.exe` in PowerShell or `./rcu` on Linux and macOS.

```sh
rcu up
rcu open
rcu catalog
rcu plan profiles/local.json
rcu apply profiles/local.json
rcu status
```

This example starts a local instance named `proxy-local`. Run `rcu stop proxy-local` to disable it and `rcu remove proxy-local` to remove its program files. `rcu down` closes CORE and its managed processes. The next `rcu up` restores enabled instances.

## Roles and platforms

RCU ships for Windows x64 / ARM64, Linux x64 / ARM64 / ARMv7 and macOS Intel / Apple Silicon. The console shows roles available on the **target host**. The table describes the bundled catalog.

| Project | Module ID | Platforms | Before starting |
| --- | --- | --- | --- |
| [RCFRP](https://github.com/RulerCor/RCFRP) | `rcfrp` | Windows x64, Linux x64 / ARM64 | Publishing client. Import invitations from the tray on Windows |
| [RCFRP](https://github.com/RulerCor/RCFRP) | `rcfrp-org` | Linux x64 / ARM64 | Organization-issued `node.json` |
| [RCFRP](https://github.com/RulerCor/RCFRP) | `rcfrp-relay` | Linux x64 / ARM64 | `frps.toml` and the certificates or other files it references |
| [RCPROXY](https://github.com/RulerCor/RCPROXY) | `rcproxy` | Windows, Linux, macOS on x64 / ARM64 | Automatic local initialization or a native data directory |
| [RCPROXY](https://github.com/RulerCor/RCPROXY) | `rcproxy-node` | Windows, Linux, macOS on x64 / ARM64 | Issued `node.json` |
| [RCRemote](https://github.com/Computerization/RCRemote) | `rcremote` | Windows x64, Linux x64, macOS ARM64 | Official Setup on Windows, a graphical desktop elsewhere |
| [RCRemote](https://github.com/Computerization/RCRemote) | `rcremote-hub` | Windows x64, Linux x64 | OAuth client ID and numeric administrator ID, or native `hub.json` |
| [RCRemote](https://github.com/Computerization/RCRemote) | `rcremote-relay` | Windows x64, Linux x64 / ARM64 / ARMv7 | Public hostname or IPv4 address and a UDP port |

The official machine installer owns RCRemote on Windows. RCU verifies and stages Setup. A local user launches and approves installation. Removing Setup leaves the installed desktop client in place. Administrators control external listeners, firewall policy, account authorization and data migration.

## Guides

- [Central CORE and ordinary nodes](docs/deployment.en.md#central-core-and-ordinary-nodes) covers HTTPS enrollment and deployment across servers.
- [Plans and modules](docs/modules.en.md) covers version pins, dependencies, fields, packages and extensions.
- The [Windows x64](profiles/windows.json) and [Linux x64](profiles/linux.json) plans install common roles in a disabled state. Preview first, as matching instance IDs will be reconciled.
- The [multi-host plan](profiles/hosts.json) assigns different roles to the CORE host and an enrolled node or registered SSH host in one preview. Replace the example alias first.
- [Building and packaging](docs/build.md) lists test commands and archive contents.

## License

Original RCU code and documentation use [MITNC 1.0](LICENSE). Commercial use requires separate permission. Dependencies and fonts retain [their own terms](THIRD_PARTY.md). Module packages come from the respective projects and are subject to their licenses.
