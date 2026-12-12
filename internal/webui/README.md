# asdf-ui — local browser interface

## Interface Preview

### Tools and versions

![Tools and versions](../../docs/ui-preview/tools-and-versions.png)

### Activity

![Activity](../../docs/ui-preview/activity.png)

### Environment

![Environment](../../docs/ui-preview/environment.png)

## Getting started

Build asdf and start its local runtime management workspace:

```sh
go build -o asdf ./cmd/asdf
go build -o /tmp/asdf-ui ./cmd/asdf-ui
/tmp/asdf-ui --asdf "$PWD/asdf"
```

Open <http://127.0.0.1:9630> in your browser. The interface shows real installed
plugins, installed versions, and the effective versions and configuration sources
for the selected project. It supports adding and updating plugins, installing and
uninstalling runtime versions, listing available versions, and setting project or
user versions. Long-running operations show their output in the activity panel.
Use “添加插件” to browse and search the plugin catalog, see repository addresses,
and add a plugin directly. Already added plugins are marked. The catalog follows
your asdf plugin-index configuration and may need network access; loading errors
can be retried. Manual name entry remains available.
The install dialog loads searchable version suggestions from the selected plugin.
Use `latest` for the latest stable release; the UI also translates an install
request for `stable` to `latest` instead of treating it as a literal version.
Use the language selector in the header to switch between Simplified Chinese and
English. English is the default; the selection is saved in your browser.

```sh
/tmp/asdf-ui --asdf "$PWD/asdf" --dir /path/to/project --port 9631
```

The project directory defaults to the directory where the server starts. Project
version changes write that directory's version file; user version changes write
the version file in your home directory. Environment-variable overrides still
take precedence. The server uses your existing asdf configuration and data
directory, binds only to `127.0.0.1`, and runs one operation at a time. Plugin and
runtime downloads require network access and the same system dependencies as the
CLI. Recent operation output is kept in memory (up to 1 MiB) until the next
operation or server restart. Press Ctrl+C to stop the server.

## 停止 asdf-ui

如果在终端前台启动，在启动它的终端中按 `Ctrl+C` 即可停止服务。
关闭浏览器页面不会停止服务。

如果找不到启动终端，先按监听端口查找进程：

```sh
lsof -nP -iTCP:9630 -sTCP:LISTEN
```

确认输出中的进程是 `asdf-ui`，记下其 PID，然后发送中断信号停止服务
（将 `<PID>` 替换为实际进程号）：

```sh
kill -INT <PID>
```

如果启动时通过 `--port` 指定了其他端口，将上面的 `9630` 替换为实际端口。
再次运行 `lsof`，没有该服务的监听记录即表示端口已释放。

## Code boundary

- `cmd/asdf-ui/`: standalone executable entry, using Go's standard flag parser.
- `internal/webui/`: HTTP API, frontend assets, tasks, tests, and this document.
- The original `asdf` CLI, help, build rules and module dependencies are unchanged.
- Read operations reuse the existing internal config, plugin-index, installation,
  and version-resolution packages. Mutation operations invoke the asdf executable
  selected with `--asdf` (defaults to `asdf` on PATH).
- This is an optional companion in the same Go module, not a standalone repository.
  Moving it to another repository would require removing dependencies on asdf's
  `internal` packages and defining a CLI or public API adapter.
- Build both binaries from the same checkout to keep configuration and command
  behavior consistent. Never point `--asdf` at the `asdf-ui` binary itself.
- UI source and assets are embedded at build time; rebuild and restart asdf-ui
  after editing them. The root Makefile continues to build only the original CLI.

To submit this feature, include `cmd/asdf-ui/` and `internal/webui/`.
Generated binaries are not part of the source change.
