# 向开源项目做贡献实操

本文以为 [asdf](https://github.com/asdf-vm/asdf) 开发可选本地界面 `asdf-ui` 为例，演示从讨论需求、整理代码，到推送分支、创建 Pull Request 的完整过程。示例使用 macOS / zsh；大部分 Git 命令也适用于其他系统。

这是一份操作指南，不代表功能已被官方接收或合并。截图来自本次操作过程，GitHub 页面布局可能随时间变化。

## 1. 先看懂整个流程

```mermaid
flowchart TD
    A[发现具体问题] --> B[阅读贡献规范、搜索已有议题]
    B --> C[提交 Feature Request，讨论范围]
    C --> D{维护者对方向的反馈}
    D -->|适合进入主仓库| E[Fork 仓库并创建开发分支]
    D -->|建议社区项目| F[评估独立仓库与接口边界]
    D -->|尚未确认| G[可先准备原型或 Draft PR 供讨论]
    G --> E
    E --> H[开发、测试、整理文档]
    H --> I[检查暂存内容并提交 commit]
    I --> J[推送分支到自己的 Fork]
    J --> K[向官方仓库创建 PR]
    K --> L[根据评审补充修改与验证]
    L --> M{维护者决定}
    M -->|需要修改| L
    M -->|接受| N[合并，随后同步仓库]
    M -->|不接收| O[保留原型或作为社区项目维护]
```

Mermaid 流程图可在支持 Mermaid 的 Markdown 阅读器及 GitHub 文件预览中查看；若编辑器显示代码块，可以在 GitHub 预览本文件。

| 名称 | 含义 | 本例 |
| --- | --- | --- |
| 官方仓库 | 维护者管理的上游项目 | `asdf-vm/asdf` |
| Fork | 自己账号下的项目副本 | `weihr18-ai/asdf` |
| 本地仓库 | 电脑上的代码及 Git 历史 | `/Users/weihr/gitops/asdf` |
| 开发分支 | 保存本次贡献的独立修改 | `hrwei` |
| commit | 本地修改快照 | `git commit` 创建 |
| Pull Request | 请求上游审查并合并修改 | 来源为 Fork 的开发分支 |

## 2. 阅读规范，先提交 Feature Request

先阅读 [asdf 贡献规范](https://github.com/asdf-vm/asdf/blob/master/CONTRIBUTING.md)，并在 Issues 中搜索相似需求。该项目要求新增功能先提交 Feature Request 讨论。

操作步骤：

1. 登录 GitHub，访问 [asdf 新建议题入口](https://github.com/asdf-vm/asdf/issues/new/choose)。
2. 选择 **Feature Request** 模板。
3. 按表单描述问题、方案、已有功能和替代办法。
4. 提交后记下 Issue 编号，例如 `#1234`。本文编号仅为示例，使用时必须替换。

可使用以下标题：

```text
Feature request: optional local web interface for managing plugins and runtime versions
```

问题描述应先说明实际困难，例如：需要执行多条命令，才能看清插件、已安装版本、当前生效版本及配置来源。方案再解释希望提供怎样的交互界面。

对于 `asdf-ui`，还应明确询问维护者：可选界面是否适合进入主仓库，还是更适合作为独立社区项目维护？原型已经存在时如实说明，不必把方案描述成已获认可。

<details>
<summary>查看实操截图：Feature Request 表单</summary>

![Feature Request 表单：标题、问题、方案、现有功能及替代方案](doc-assets/feature-request-form.png)

</details>

## 3. Fork 仓库，并确认远程地址

在 [官方仓库](https://github.com/asdf-vm/asdf) 点击 **Fork**，创建个人副本。

本文保持以下命名，后续所有命令都沿用它：

```text
origin = 官方仓库 https://github.com/asdf-vm/asdf.git
fork   = 个人仓库 https://github.com/weihr18-ai/asdf.git
```

如果已经在本地克隆了官方仓库，直接进入它：

```sh
cd /Users/weihr/gitops/asdf
git remote -v
```

如果尚未克隆，先在希望存放代码的目录执行：

```sh
git clone https://github.com/asdf-vm/asdf.git
cd asdf
```

然后添加个人远程仓库：

```sh
git remote add fork https://github.com/weihr18-ai/asdf.git
git remote -v
```

如果提示 `remote fork already exists`，先查看已有地址：

```sh
git remote get-url fork
```

只有地址错误时才修改：

```sh
git remote set-url fork https://github.com/weihr18-ai/asdf.git
```

如果一开始克隆的是自己的 Fork，`origin` 通常指向个人仓库。请先识别实际地址，再决定远程命名，不要直接照搬本文后面的 `origin/master`。

## 4. 创建独立开发分支

```sh
git status --short
git switch -c hrwei
git branch --show-current
```

本例使用 `hrwei`；新贡献也可以使用 `feat/local-web-ui` 等体现意图的名称。如果 `hrwei` 已存在，使用 `git switch hrwei`，无需重复创建。

新功能应在独立分支开发。若当前有未提交修改，先检查其归属；从当前分支创建新分支，通常会保留这些工作区修改，但它们还没有成为提交。

```mermaid
flowchart LR
    U[官方 origin/master] -->|创建开发分支| B[本地 hrwei]
    B -->|git add + git commit| C[本地功能提交]
    C -->|git push fork hrwei| R[个人 Fork 的 hrwei]
    R -->|Pull Request| U
```

## 5. 核对提交作者与登录身份

Git 提交作者与 GitHub 登录认证是两套信息：

| 信息 | 用途 | 查看或配置 |
| --- | --- | --- |
| `user.name` | commit 作者显示名 | `git config user.name` |
| `user.email` | commit 作者邮箱 | `git config user.email` |
| GitHub 用户名 | GitHub 账号身份 | 本例为 `weihr18-ai` |
| Token / SSH 密钥 | 验证推送权限 | 通过本机认证流程使用 |

查看当前配置：

```sh
git config user.name
git config user.email
```

为当前仓库配置作者，替换下方示例值后执行：

```sh
git config --local user.name "你的显示名"
git config --local user.email "你的GitHub已验证邮箱"
```

也可以使用 GitHub 账号设置中提供的 noreply 邮箱。配置只影响后续提交，不会自动改写已有提交。

如果自己的最近一次提交尚未推送，且确实需要修正作者，可执行：

```sh
git commit --amend --reset-author --no-edit
```

这会改变提交编号。已经推送或其他人正在使用的历史，不应为了修改作者而随意重写。

## 6. 开发功能，并整理代码边界

本例将界面整理为独立入口与实现目录：

```text
cmd/asdf-ui/
├── main.go                     独立命令入口
└── main_test.go                入口测试

internal/webui/
├── server.go                  HTTP API、操作任务与日志
├── server_test.go             接口及行为测试
├── README.md                  构建、启动和停止说明
└── assets/                    页面、交互脚本和样式
```

该目录树仅展示核心结构，实际文件以仓库为准。界面以独立程序启动，但仍复用 asdf 的内部模块；若拆分到另一个仓库，需要进一步移除这些内部依赖。

开发过程中经常检查改动：

```sh
git status --short
git diff --stat
git diff
```

关注本次需求涉及的文件。IDE 配置、下载缓存、生成的可执行文件，应与源代码区分。项目根目录的 `asdf` 是构建产物，当前已被 `/asdf` 忽略规则排除。

## 7. 构建、测试并实际体验

先准备 `go.mod` 要求的 Go 工具链和项目所需测试依赖；本文使用 `go` 命令代表可正常工作的 Go 环境。

```sh
# 分别构建原 CLI 和界面；将产物放到临时目录，避免混入源码。
go build -o /tmp/asdf-cli ./cmd/asdf
go build -o /tmp/asdf-ui ./cmd/asdf-ui

# 执行本次新增模块的测试。
go test -race ./cmd/asdf-ui ./internal/webui

# 启动本地界面，管理当前项目。
/tmp/asdf-ui --asdf /tmp/asdf-cli --dir "$PWD"
```

打开 `http://127.0.0.1:9630`。按 `Ctrl+C` 停止服务。若端口被占用，可附加 `--port 9631`。

验证插件搜索、版本展示、配置来源、操作日志等行为。涉及安装、卸载或修改版本文件时，使用明确的测试目标或临时项目，避免把真实开发环境当作一次性测试数据。

准备好项目完整测试依赖后，再按贡献规范运行更广泛的检查：

```sh
go test -race ./...
git diff --check
```

`git diff --check` 用于检查已跟踪文件差异中的空白问题，不代替测试。测试覆盖范围、缺失依赖及未验证项，都应如实写入 PR。

若本机遇到 `LC_ALL=C.UTF-8` 的 Bash locale 警告，可对测试进程单独使用兼容 locale：

```sh
go test -exec 'env LC_ALL=C' -race ./cmd/asdf-ui ./internal/webui
```

这不代表所有运行错误都由 locale 导致，仍需阅读真正的失败原因。

## 8. 精确暂存并创建提交

先查看已有暂存内容，确认没有其他工作混入：

```sh
git diff --cached --stat
```

对本例界面代码进行精确添加：

```sh
git add cmd/asdf-ui/ internal/webui/
git diff --cached --stat
git diff --cached --check
git diff --cached
```

检查完毕后提交：

```sh
git commit -m "feat: add an optional local web interface"
git log -1 --oneline
git status --short
```

这会暂存这两个目录内当前所有变化，包括新增文档和图片；提交前仍要逐项确认。仅希望提交某些文件时，应给出更精确的文件路径。

`git commit` 保存的是本地快照，尚未上传 GitHub。如果该功能已经提交，就不必重复创建相同提交。

## 9. 推送到自己的 Fork

```sh
git push -u fork hrwei
```

`-u` 会建立本地分支与远程分支的跟踪关系。成功后可查看：

```sh
git branch -vv
git ls-remote --heads fork hrwei
```

随后在个人 Fork 页面切换到 `hrwei`，确认代码已经出现。不要将“GitHub 仓库中有分支”误认为“官方已经合并”。

### 9.1 连接超时或 Empty reply from server

先做只读连接检查：

```sh
git ls-remote fork HEAD
```

这类错误可能来自网络或代理，并不直接证明用户名、Token 错误。本次操作中，本机 Xray 在 `10808` 端口提供代理，通过它可读取 GitHub 仓库。

仅在自己的代理确实运行于这个端口时使用：

```sh
git -c http.proxy=socks5h://127.0.0.1:10808 ls-remote fork HEAD
git -c http.proxy=socks5h://127.0.0.1:10808 push -u fork hrwei
```

`-c` 只影响当前命令。其他人的代理地址与端口应按实际配置替换。

### 9.2 Invalid username or token

GitHub 的 HTTPS Git 操作不支持使用账号登录密码。可通过 GitHub CLI、凭据管理器、PAT 或 SSH 完成认证；本文继续使用 HTTPS + PAT。详见 [GitHub Token 说明](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens)。

创建 fine-grained Token 时，为个人 Fork 选择：

- Resource owner：自己的 GitHub 账号。
- Repository access：Only select repositories，勾选自己的 `asdf`。
- Repository permissions：Contents → Read and write。
- 设置合适的过期时间。

Token 必须属于有权写入该 Fork 的账号。登录浏览器成功，不代表终端 Git 已完成认证。

若要忽略已有错误凭据，并明确指定本例用户名：

```sh
git -c http.proxy=socks5h://127.0.0.1:10808 \
    -c credential.helper= \
    -c credential.username=weihr18-ai \
    push -u fork hrwei
```

出现 Password 提示后，在自己的终端粘贴 Token 并回车；输入不显示字符是正常现象。不需要代理时，移除 `http.proxy` 那一行。

不要把 Token 写进命令、仓库地址、源文件或公开截图，也不要发到聊天中。上述 `credential.helper=` 只在本次命令中跳过凭据助手，不会持久保存 Token。

## 10. 创建 Pull Request

在自己的 Fork 页面选择 **Compare & pull request**。核对方向：

```text
base repository：asdf-vm/asdf
base branch：master
head repository：weihr18-ai/asdf
compare branch：hrwei
```

不同项目默认分支可能是 `main`，应以目标项目实际设置为准。

<details>
<summary>查看实操截图：PR 分支方向、标题和描述</summary>

![PR 创建页面：从个人 Fork 的 hrwei 分支合入官方 master 分支](doc-assets/pull-request-form.png)

</details>

建议标题：

```text
feat: add an optional local web interface for runtime management
```

描述可按以下结构填写；将 `#1234` 换成真实 Feature Request 编号，并把验证项改成自己实际执行的结果：

````markdown
# Summary

Add an optional asdf-ui executable for managing plugins and runtime versions
through a local browser interface.

Related to #1234.

## Implementation

- Add a standalone entry point in cmd/asdf-ui.
- Keep the server, embedded frontend, tests, and documentation in internal/webui.
- Reuse internal packages for state queries and invoke a selected asdf CLI for
  management operations.
- Bind the server to 127.0.0.1.
- Keep the existing CLI entry point unchanged.

## Validation

List the builds, tests, and manual checks actually completed, including their
results and any limitations. Do not claim that the full suite passed if only
targeted tests were run.

## Other Information

The implementation still depends on asdf internal packages. Feedback on the
scope and whether this should be maintained as a community project is welcome.
````

Feature Request 尚未讨论充分时，可以先创建 **Draft pull request**。页面显示“可自动合并”仅表示当前没有检测到合并冲突，不代表评审通过或符合项目接收方向。

## 11. 根据评审修改，持续更新同一个 PR

在原开发分支上继续修改、测试和提交：

```sh
git switch hrwei
# 完成修改后，替换为实际涉及的文件。
git add cmd/asdf-ui/ internal/webui/
git diff --cached
git commit -m "fix: address review feedback"
git push fork hrwei
```

推送到同一个来源分支，原 PR 会随之更新，通常无需新建 PR。

如果需要同步官方主分支，先保证工作区干净，再合并更新。以下流程沿用本文 `origin=官方仓库` 的命名：

```sh
git status --short
git fetch origin
git switch hrwei
git merge origin/master
```

如有冲突，编辑冲突文件、检查内容、精确 `git add`，再执行 `git commit`。合并过程尚未完成且希望取消时，可用 `git merge --abort`；开始前工作区应保持干净。

合并更新后重新运行相关检查，再推送：

```sh
git push fork hrwei
```

本文采用 merge 同步方式，不要求重写历史或强制推送。项目若规定使用 rebase，应遵循其规范并确认协作者是否使用该分支。

## 12. 提交前检查清单

- [ ] 阅读贡献规范，并搜索过已有 Issue / PR。
- [ ] 新功能已关联 Feature Request，描述了需求和范围。
- [ ] 当前位于正确的开发分支，远程地址指向预期仓库。
- [ ] 作者姓名和邮箱符合个人贡献身份。
- [ ] 暂存区只有本次需要的源码、测试、文档和图片。
- [ ] 未混入 Token、可执行文件、IDE 配置或临时下载文件。
- [ ] 构建和测试结果已记录，未验证项也已说明。
- [ ] PR 来源和目标分支正确。
- [ ] 未将分支上传成功、无合并冲突误认为已通过官方评审。

## 命令速查

| 目的 | 命令 |
| --- | --- |
| 查看工作区 | `git status --short` |
| 查看远程 | `git remote -v` |
| 新建分支 | `git switch -c hrwei` |
| 切换已有分支 | `git switch hrwei` |
| 查看未暂存差异 | `git diff` |
| 精确暂存 | `git add cmd/asdf-ui/ internal/webui/` |
| 查看暂存差异 | `git diff --cached` |
| 检查暂存空白问题 | `git diff --cached --check` |
| 创建提交 | `git commit -m "feat: add an optional local web interface"` |
| 推送并关联分支 | `git push -u fork hrwei` |
| 获取上游引用 | `git fetch origin` |
| 合并上游更新 | `git merge origin/master` |
| 查看分支跟踪关系 | `git branch -vv` |

## 参考资料

- [asdf 贡献规范](https://github.com/asdf-vm/asdf/blob/master/CONTRIBUTING.md)：项目特定要求，尤其是新功能讨论流程。
- [GitHub：向项目做贡献](https://docs.github.com/en/get-started/exploring-projects-on-github/contributing-to-a-project)：Fork、分支、推送和 PR 的标准流程。
- [GitHub：管理 Personal Access Token](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens)：认证方式及 Token 配置。
