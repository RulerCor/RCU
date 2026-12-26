# Deployment and operations

[Home](../README.en.md) · [简体中文](deployment.md) · [Plans and modules](modules.en.md)

## Start CORE

Extract RCU for the target platform. Use a dedicated, unprivileged account. Desktop roles need a graphical session. Commands assume the program is on PATH. In PowerShell you can use `.\rcu.exe` instead of `rcu`.

| Command | Behavior |
| --- | --- |
| `rcu` | Start in the foreground and open the console, or open the existing console for this home |
| `rcu up` | Start in the background and show status. `rcu up profiles/windows.json` also applies a plan |
| `rcu serve` | Run in the foreground for a service manager. Add `--browser` to open the console |
| `rcu open` | Sign in with the local browser |
| `rcu link` | Print a single-use local link valid for 60 seconds. Keep it out of logs and messages |
| `rcu down` | Stop managed processes in reverse dependency order and exit CORE. Enabled instances return at the next startup |
| `rcu help` | Show commands and flags |

The console listens only on `127.0.0.1:17880`. For an available port use `rcu up --port 0`. Browser sessions last up to 12 hours in the current tab. After restarting CORE, sign in again with `rcu open`. Keep the local control API off public networks.

The default home is `%LOCALAPPDATA%\RCU` on Windows, `$XDG_CONFIG_HOME/rcu` or `~/.config/rcu` on Linux, and `~/Library/Application Support/rcu` on macOS. Set `RCU_HOME` or pass `--home DIR` consistently to select a different home. Start with an empty directory on a local disk supporting ACLs on Windows or mode `0700` on Unix. One CORE process owns a home. Restart to change `--port`, `--packages` or `--offline`.

| Path | Purpose |
| --- | --- |
| `apps/<id>/<sha256>/` | Verified program files. Avoid manual changes |
| `data/<id>/` | Working directory, native configuration, keys and application data. Keep the `.rcu-module` ownership marker |
| `packages/` | Offline files. Use `vX.Y.Z/filename` for identical names across releases |
| `cache/` | Packages indexed by SHA-256, used for offline repair and rollback |
| `catalog/` | Registered and refreshed descriptors |
| `state.json` | Current and previous deployment state. Avoid editing while running |
| `logs/` | Background `core.log` and module output. Instance logs rotate at approximately 2 MiB with one previous file |
| `connection.json` | Local API address and credentials while running. Keep private |

## Install roles

Starting with RCFRP v0.10.1, RCPROXY v0.2.0 and RCRemote v1.9.8, server executables start through RCU CORE or an enrolled node. From CORE, run `rcu --host edge-one refresh` and `rcu --host edge-one upgrade ID` to update a remote instance. Omit `--host` for CORE-local instances. Preserve native configuration and state when migrating and disable the previous startup and update jobs.

`rcu catalog` lists available roles. `install` creates a disabled instance. `start` starts and enables it. `stop` stops and disables it. `restart` also starts a disabled instance. `configure` merges the provided settings. Runtime changes restart affected processes.

### RCFRP

```sh
rcu install rcfrp
rcu start rcfrp
```

The publishing client uses `127.0.0.1:17890`. Only one process can own this port. On Windows, `rcu show rcfrp` opens the native window. Use the tray to import invitations. Keep `Mode` set to `fixed` in `rcfrp-update.json` so the client leaves program updates to CORE.

On Linux, install the organization node with `rcu install rcfrp-org`. Copy its assigned `node.json` and accompanying files into the instance directory following the [organization guide](https://github.com/RulerCor/RCFRP/blob/main/docs/organization.md#english), then run `rcu start rcfrp-org`. For a standalone relay use `rcfrp-relay` with [`frps.toml` and certificates](https://github.com/RulerCor/RCFRP/blob/main/docs/deployment.md). Give each instance a single supervisor.

### RCPROXY

```sh
rcu install rcproxy --as office port=8787 nodePort=9443
rcu start office
rcu configure office port=8788
rcu status
```

Local mode listens only on loopback. First startup creates `local/`. Sign in with `local/admin.key` from the data directory. The console port is adjustable. The built-in node port is fixed at initialization. To use a different node port, create another instance with its own console port. Reinstalling under the same ID reuses the saved local node port. An explicitly conflicting node port is rejected.

For an existing organization, run `rcu install rcproxy --as org mode=native`. Place a **complete, consistent copy taken while the service was stopped** in `data/org/data/`, including `hub.json`, `admin.key` and `organization.db`. For a standalone node, run `rcu install rcproxy-node --as edge`, put the issued `node.json` in `data/edge/`, then run `rcu start edge`. Check domain names, certificates and listener addresses. See [RCPROXY deployment](https://github.com/RulerCor/RCPROXY/blob/main/docs/deployment.en.md).

### RCRemote

- **Desktop client.** On Windows x64, `rcu install rcremote` stages the official machine installer. Launch it locally with `rcu setup rcremote` and approve the Windows prompts. `rcu desktop` opens a registered machine client. `rcu system-apps` opens the Windows apps list. `rcu remove rcremote` removes only the staged installer. On Linux x64 and macOS ARM64, use `rcu start rcremote` in a graphical session with the required platform permissions.
- **Organization service.** Install `rcremote-hub`. Enter a GitHub OAuth client ID with Device Flow enabled and a numeric administrator ID. No OAuth client secret is required. Local mode defaults to port `9800` and `30` Mbps per session. First startup creates admin and join keys under `keys/` and stores the database under `state/`. CORE generates `rcremote-local.json`. For external relays, organization enrollment and custom access policies, use `mode=native` and provide your own [`hub.json` and associated files](https://github.com/Computerization/RCRemote/tree/main/RCRemote/bins/hub).
- **Relay.** Install `rcremote-relay`. Set `host` to the advertised hostname or IPv4 address without a scheme or port. `port` defaults to `9100` and `rooms` defaults to `64`. Select `managed=personal` for an independent relay or `managed=managed` for an organization relay. Starting opens a UDP listener. Check network policy and protect `relay.key` in the data directory. For an organization, copy the matching relay key through a secure channel as directed by the original project. CORE leaves firewall changes and key distribution to administrators.

`rcu folder ID` opens the data directory locally. Use `rcu status --json` to locate directories on a remote host. Native permissions, access control, certificates and user authorization remain with the respective projects.

## Deploy, update and recover

```sh
rcu plan profiles/linux.json
rcu apply profiles/linux.json
rcu export > saved.json
rcu events
rcu verify
rcu refresh
rcu status --json
```

- `profiles/linux.json` targets Linux x64. CLI and browser previews check modules, versions, dependencies, settings, known ports and required files. Application performs the actual download, verification, native checks and readiness probes. Use `rcu cancel` to interrupt an active deployment.
- A single-host plan uses top-level `modules`. A multi-host plan groups instances by `hosts`. Matching IDs use the full specified configuration with defaults for omitted settings. Unlisted instances remain installed. Dependants may restart as part of a dependency change. Export captures instance IDs, versions and non-secret settings. Back up application databases, credentials and external configuration separately. Exports can still contain hostnames and administrator IDs. Save them securely as UTF-8.
- `rcu refresh` checks stable releases of the built-in projects on GitHub. Each known platform must have a matching asset and SHA-256 digest. Use `rcu upgrade ID` to update an instance. For Windows Setup this only updates the downloaded installer. Back up application data and plan for interruptions.
- `rcu verify ID` checks managed files. For damaged files, stop the instance and run `rcu repair ID`. `rcu logs ID` reads up to 64 KiB of local process output on the target host. Treat raw logs as sensitive. The console shows operation events only.
- Known HTTP services have local readiness probes. Other roles use process liveness. Verify application connectivity separately. Unexpected exits trigger up to three retries by default. Clean exits do not trigger a retry. Use `--restart never` to disable retries. Dependants wait while required instances are unavailable.
- CORE stages all required packages before switching processes. It starts dependencies first and attempts to restore previous processes on failure. `rcu rollback` restores versions, settings and enablement from the preceding deployment. Keep separate backups of databases, keys, external files and machine installations. Older packages must still be available in the cache, offline directory or upstream release.

## Offline deployment

On a connected computer choose a platform and roles. Omit the role list to include every available role for that platform. Choose a new output directory.

```sh
rcu bundle offline-linux rcfrp-org rcproxy rcremote-relay --platform linux-amd64
```

Transfer the output alongside the target platform's RCU binary. Verify `SHA256SUMS` from a trusted source. On Linux, run `sha256sum -c SHA256SUMS` inside the bundle. If the target already includes the same catalog versions, use the plan directly. For a newer catalog or custom products, review and register each trusted descriptor first.

```sh
rcu validate catalog/rcfrp.json
rcu register catalog/rcfrp.json
rcu up --offline --packages packages
rcu plan plan.json
rcu apply plan.json
rcu verify
```

Bundles contain the selected releases, full descriptors of the corresponding products, a disabled version-pinned plan and checksums. `--offline` disables CORE downloads and release discovery. Modules follow their own network settings. `RCU_PACKAGES` is the environment equivalent of `--packages`.

## Central CORE and ordinary nodes

Node mode requires RCU v0.2.0 or later.

Run CORE on one server and the RCU node on each additional server. The same executable provides both roles. Nodes connect outbound to a dedicated HTTPS listener. The console remains on loopback. Use a server certificate trusted by every node. With an internal CA, add `--node-ca /path/ca.pem` when enrolling a node to include the public CA certificate in its credential file. In v0.2.2 and later, apply the CORE role again to load replacement certificate files.

### Switch the local server role

Starting with v0.2.2, open the target server's local console with `rcu open`. Select **Role**, choose **CORE** or **Node**, and click **Apply role**. Configure the HTTPS listener and TLS file paths when accepting nodes for the first time. To join another CORE, import the enrollment JSON it issued. RCU saves both configurations for future switches.

```sh
rcu role
rcu role core --node-listen 0.0.0.0:17881 --tls-cert /path/fullchain.pem --tls-key /path/privkey.pem
rcu role node --node-config /path/edge-one.json
rcu role core
```

Running modules and the console session stay active during the switch. Once a role is saved, RCU uses `role.json` on subsequent launches. This file contains the active role and the saved settings, including the node credential. When a CORE becomes a node, its former nodes lose their management connection. Issue enrollment files on the destination CORE and apply them on those nodes to move them.

On the central server, run CORE and enroll each node under the same account and RCU home:

```sh
rcu serve --node-listen 0.0.0.0:17881 --tls-cert /path/fullchain.pem --tls-key /path/privkey.pem
# In a second shell
umask 077
rcu enroll edge-one https://rcu.example.com:17881 > edge-one.json
```

Transfer the credential securely to the node service account. On Linux, set its permissions to `0600`. Provide each node its own credential. On the target server:

```sh
rcu serve --node-config /path/edge-one.json
```

Use the same RCU home to retain existing RCU-managed modules. Stop the previous RCU process before starting the new one. For persistent operation, use the systemd unit below with the appropriate startup arguments. From an administration computer, forward the local console with `ssh -L 17880:127.0.0.1:17880 user@rcu.example.com`. Run `rcu link` on the CORE server and open its one-use link on the administration computer.

Ordinary nodes accept module changes from the central CORE. Local access provides status, plan previews, file verification, and access to instance directories.

On CORE, `rcu status` shows node availability, and `rcu --host edge-one status` shows the target catalog and instances. Run `rcu unenroll edge-one` to revoke the credential. Running modules continue under their local manager.

In the [multi-host plan](../profiles/hosts.json), `local` means the CORE host. Use node names for the other targets. Set `enabled: true` to start a role after deployment. Targets retrieve packages for their platform. Install roles disabled when they need native configuration, supply the files on each target, then apply an enabled plan. Windows RCRemote desktop Setup still requires local confirmation. Register custom descriptors on each target that uses them.

Nodes reconnect automatically and continue running enabled modules if CORE is unavailable. After a lost connection, check the target state before retrying a change. CORE does not resend delivered jobs.

## SSH hosts

Install RCU and start CORE on the target. The SSH account must be able to run `rcu bridge` non-interactively under the same account and home directory. The default home is recommended. Configure an OpenSSH alias, verify and save the host key, then confirm unattended login works. Use an alias starting with a lowercase letter and containing only lowercase letters, digits and hyphens.

```sh
rcu hosts add edge-one
rcu --host edge-one status
rcu --host edge-one plan profiles/linux.json
rcu --host edge-one apply profiles/linux.json
rcu hosts remove edge-one
```

Local CORE forwards management requests over OpenSSH to registered aliases. The console's host selector shares this list. OpenSSH uses the user configuration by default. To use a dedicated configuration, place `ssh_config` in the RCU home. Host key verification is mandatory. Agent and port forwarding are disabled. The target retrieves its own packages. Register descriptors, launch installers, open desktop windows or folders, read raw logs and start or stop CORE directly on the target. Removing an alias only removes the management entry.

### Publish a shared organization code

RCFRP and RCRemote members can join through one RCU code. As the CORE service user, prepare a private JSON file with three fields. Set `origin` to the stable public HTTPS origin of CORE. Set `rcfrp` to the full JSON object from a public `.rcorg` invitation and `rcremote` to a native `RCR-ORG-` join code. Forward `/rcu/organization/v1/*` and `/rcu/node/v1/*` to the same RCU HTTPS listener with their Authorization headers.

```sh
rcu organization set organization-input.json
rcu organization code
```

Share the resulting `RCU-ORG1-` code privately. Members enter it in either product and complete the usual GitHub sign-in and organization authorization. Updating the invitations with `set` preserves the code when the origin stays the same. Run `rcu organization rotate` to replace the code immediately. Manage product invitations and account sessions in the respective products. Include `organization.json` from the RCU home in private backups to preserve the code.

### Deploy to several hosts

Under **CORE host → Deploy** (or **Local → Deploy** in standalone mode), click **Select roles** next to an enrolled node or registered SSH alias. CORE reads the target catalog and excludes installed modules. Select roles for the local computer and remote hosts, then click **Review plan**. This installs disabled instances. Use **Reload roles** to refresh a target after its configuration changes.

For custom instance names, settings, dependencies and enablement, replace `edge-one` in the [multi-host example](../profiles/hosts.json) with an enrolled node name or registered SSH alias. Select **CORE host** or **Local** in the console and import the file on **Deploy**, or use these commands locally without `--host`.

```sh
rcu plan profiles/hosts.json
rcu apply profiles/hosts.json
rcu --host edge-one status
```

CORE checks every host and pins each target's package versions and deployment revision. If any preflight fails, no deployment starts. After successful checks, each machine downloads, installs and switches in file order. Each machine commits independently. A failure stops further work and lists completed targets. Verify actual state after connection interruptions. To revert, review each target's previous deployment before using `rcu rollback` or `rcu --host edge-one rollback` individually. Give each home a single target name.

## Linux user service

An optional [systemd user unit](../deploy/rcu.service) runs background roles. Place the executable at `~/.local/bin/rcu` and ensure non-interactive SSH sessions can find it.

```sh
mkdir -p ~/.local/bin ~/.config/systemd/user
install -m 755 ./rcu ~/.local/bin/rcu
install -m 644 deploy/rcu.service ~/.config/systemd/user/rcu.service
systemctl --user daemon-reload
systemctl --user enable --now rcu.service
systemctl --user status rcu.service
```

Stop any CORE already using the same home first. Once managed by systemd, use `systemctl --user stop rcu.service`. For unattended startup, enable linger for the service account, for example `sudo loginctl enable-linger rcu`. Use `systemctl --user edit rcu.service` to set the central or node startup arguments. Put an empty `ExecStart=` before the replacement command.
