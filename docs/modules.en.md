# Plans and module descriptors

[Home](../README.en.md) · [简体中文](modules.md) · [Deployment](deployment.en.md) · [Plan schema](../schemas/plan.schema.json) · [Descriptor schema](../schemas/module.schema.json)

RCU uses two `rcu/v1` documents. A **product descriptor** defines trusted release sources, entry points and configurable fields. A local operator registers it. A **deployment plan** refers to trusted roles, instances and settings. Both are UTF-8 JSON documents up to 1 MiB each. Schemas provide editor assistance. The target CORE performs the final checks.

## Deployment plans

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

- `module` selects a role. `id` identifies an instance on one host and defaults to the role ID. Use 1–40 lowercase letters, digits or hyphens, starting with a letter. Reserved device names, `constructor` and `prototype` are unavailable. Each home supports up to 64 instances.
- `version` optionally pins `vX.Y.Z`. For a new instance it must match the catalog. Installed instances can keep their current version. Omitting it selects the catalog version. `rcu export` produces a full plan with pins. Check versions and platforms before transferring a plan.
- `enabled` controls startup now and on future CORE starts. It defaults to `false`. `restart` is `on-failure` or `never`. `requires` lists local instance IDs. The graph must be acyclic and enabled instances need enabled dependencies. Dependencies govern startup order and recovery. They do not distribute secrets or configure networking.
- All `settings` values are strings. A plan replaces settings for the listed instances and fills omitted values from defaults. To change just one value, use `rcu configure office port=8788`. Set dependencies with `rcu configure edge --requires office` or clear them with `--requires=`.
- Plans cannot delete instances. Unlisted instances stay installed. Remove dependencies before explicitly running `rcu remove ID`. Reusing that ID for the same role reuses the retained native data.

Use `rcu plan FILE --json` to review resolved versions, defaults, enablement, actions and dependent restarts. Apply with `rcu apply FILE`. Reapplying an identical complete plan leaves unchanged processes running. `rcu plan -` and `rcu apply -` read standard input. Plans cannot run arbitrary shell commands or copy application data.

## Multi-host plans

[`profiles/hosts.json`](../profiles/hosts.json) replaces top-level `modules` with `hosts`. Each item has a `host` and its own `modules`. Use `local` or a registered SSH alias. A preview returns a `revision` guard for stale changes. A plan can include 1–16 distinct hosts and up to 128 instances in total, subject to the 64-instance limit on each machine. Dependencies stay within each host. Only local CORE can initiate forwarding. Nested forwarding is rejected. See [execution order and recovery](deployment.en.md).

## Add a product

1. Run as a foreground process. Read and write the working directory. Leave the program directory unchanged. Build for each supported platform. Avoid self-daemonization or self-updating binaries.
2. Run `rcu scaffold` on a local release file. Replace the example product, repository, version, role, package and entry with your actual values. Omit the entry for raw executables.
3. Add bilingual titles, descriptions, settings and additional platforms. Review the source and publisher and run `rcu validate rcu.json`. Registration trusts the program to run under the CORE account. Modules are not sandboxed.
4. Test in a clean home. Verify startup, shutdown, upgrade and data retention after removal. Place `rcu.json` at the product repository root and document roles, platforms, native files, standalone use and a link to [RCU](https://github.com/RulerCor/RCU) in the README.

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

`scaffold` inspects the archive without executing the entry. `validate` checks structure, role ownership and version conflicts. Check publisher identity and release digests independently. `register` is a target-local CLI action that asks a running CORE to reload. `unregister` removes a custom product from the catalog while keeping installed instances manageable. `rcu reload` rereads local descriptors after manual edits.

## Descriptor fields

See [RCFRP](../internal/rcu/catalog/rcfrp.json), [RCPROXY](../internal/rcu/catalog/rcproxy.json) and [RCRemote](../internal/rcu/catalog/rcremote.json). Custom products use `driver: "process"`. CORE maintains the built-in native drivers.

| Field | Contract |
| --- | --- |
| `product`, `repository`, `version` | Unique product, GitHub `owner/repo` and stable `vX.Y.Z` tag |
| `roles[]` | 1–32 roles with globally unique `id` values. The console uses `title`, `description`, `titleEn` and `descriptionEn` |
| `files[]` | Required regular files relative to the data directory, using forward slashes |
| `fields[]` | Up to 32 settings with `key`, `label`, `labelEn`, `kind` and `default`. Add `options` or `min` and `max` as needed |
| `args[]` | Up to 64 fixed arguments. `{key}` is replaced with the setting. Each element is passed as one argument |
| `packages` | Keys are `windows-amd64`, `windows-arm64`, `linux-amd64`, `linux-arm64`, `linux-arm`, `darwin-amd64` or `darwin-arm64`. `linux-arm` targets ARMv7 |
| `file`, `size`, `sha256`, `entry` | Release filename, exact byte count, lowercase SHA-256 hex digest and relative executable path. For raw programs, entry and filename match |

A `process` role whose executable accepts these arguments can include the following fields.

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

`port` accepts 1024–65535. `number` uses inclusive integer bounds. `choice` uses the provided options. `host` takes a hostname or a specified, non-multicast IPv4 address. `account` is a positive numeric ID. `oauth` is an alphanumeric client ID. Keep secrets in protected native files and out of settings and command arguments. Generic roles use process liveness checks. Native drivers can also check ports and HTTP readiness.

ZIP, tar.gz and raw executables are supported. Limits are 512 MiB per package, 1 GiB extracted and 4096 entries. Traversal, links, special files and duplicate paths are rejected. Only the entry receives execute permission. Use a single executable or a self-contained package.

## Maintain a release

Publish stable program files first. Then update `rcu.json` at the repository root. Keep a descriptor containing the package digest outside that package. Preserve product identity, repository and existing role drivers. Increment the version for a changed release. Same-version replacements and silent downgrades are rejected.

For built-in projects, use `rcu refresh` to discover stable releases and `rcu manifest RCFRP > rcu.json` to export the trusted descriptor. For custom products, generate and register the new descriptor. Catalog changes leave installed versions in place. Use `rcu upgrade ID` to switch an instance. Check `rcu events` and local logs on failure.
