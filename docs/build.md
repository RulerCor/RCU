# 构建与打包 / Build and package

[首页](../README.md) · [Home](../README.en.md) · [模块接入](modules.md) · [Module contract](modules.en.md)

## 构建 / Build

需要 Go 1.26 或更新版本。运行以下命令即可构建单文件程序。控制台、字体和内置描述直接随程序嵌入，无需前端依赖安装。Windows 的可执行文件名为 `rcu.exe`。

Use Go 1.26 or later. The console, font and catalog are embedded in a single binary. There is no separate frontend dependency installation. Windows builds produce `rcu.exe`.

```sh
go mod verify
go vet ./...
go test -count=1 ./...
go build -trimpath -o rcu ./cmd/rcu
```

Windows 可用 `go build -trimpath -o rcu.exe ./cmd/rcu`。在支持竞态检测且有 C 编译器的开发机上运行 `go test -race ./...`。

On Windows, use `go build -trimpath -o rcu.exe ./cmd/rcu`. On supported development systems with a C compiler, run `go test -race ./...`.

## 集成测试 / Integration tests

默认测试使用临时目录和本地测试进程。`RCU_TEST_PACKAGES` 指向可信发行文件的绝对目录时，测试会校验并暂时启动所支持的本机角色。仅在独立测试环境启用。Linux 的 `TestIsolatedFleet` 额外要求仅有回环设备的网络命名空间以及 `RCU_TEST_NETNS=1`。测试图形客户端需提供隔离的显示服务器。测试结束后临时实例关闭。

The default tests use temporary directories and local fixture processes. Set `RCU_TEST_PACKAGES` to an absolute directory of trusted release files to verify and briefly launch supported local roles on an isolated test machine. Linux `TestIsolatedFleet` also requires a loopback-only network namespace and `RCU_TEST_NETNS=1`. Provide an isolated display server to exercise the graphical client. Test instances stop on completion.

## 发行 / Release

使用 Python 3.10+ 标准库和 Go 交叉编译。默认生成 7 个压缩包和 `dist/SHA256SUMS`，用 `--target` 和 `--out` 可选定平台与输出目录。运行完整命令前确认版本与 `internal/rcu/types.go` 一致。

Use Python 3.10+ and Go. The full build creates seven archives and `dist/SHA256SUMS`. Select platforms and the output directory with `--target` and `--out`. The version comes from `internal/rcu/types.go`.

```sh
python scripts/release.py --target linux-amd64 --out dist/linux
python scripts/release.py
```

Windows 正式发行包在可使用 Windows SDK `rc.exe` 和 MSVC `cvtres.exe` 的开发者命令行中构建。以下命令会加入图标、文件版本和普通用户运行清单。程序以当前账号权限运行。

For Windows release resources, open a developer shell with the Windows SDK `rc.exe` and MSVC `cvtres.exe` on PATH. The following command embeds the icon, file version and as-invoker application manifest.

```sh
python scripts/release.py --windows-resources
```

发行包按明确文件清单构建。独立模块由对应项目分发，可使用 `rcu bundle` 另行准备。版本更新时核对每个产品的发行标签、平台、入口和摘要，并同步各自仓库根目录中的 `rcu.json`。

The release script uses an explicit file list. Module publishers distribute their own binaries. Prepare them separately with `rcu bundle`. For catalog changes verify release tags, platform assets, entries and digests and synchronize the corresponding repository's root `rcu.json`.
