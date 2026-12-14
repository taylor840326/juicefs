# 双仓协作、版本升级与发布矩阵（需求与方案）

本文把「官方仓跟随上游 / 定制仓承载需求 / 版本升级适配 / tag 触发 CI 与 Release / 二进制兼容矩阵」这一组工程需求落盘，作为后续定制开发的执行依据。文档中的数字均为 2026-12-14 在工作区实测所得，命令附在第 10 节。

## 1. 背景与问题

JuiceFS QoS 的定制代码目前挂在一个基于 `v1.3.0` 的分支 `qos` 上，而社区版在 2025-12 之后已经发布到 `v1.4.2`。随之而来的是四个工程问题：

1. 上游持续发版，定制代码需要可重复地适配到新 tag，而不是一次性手改；
2. 定制仓（fork）需要能自己出二进制，不能长期依赖工作区里手工编译的产物；
3. fork 目前没有任何 CI/Release 记录，tag 推送后是否会自动出包、缺什么，没有结论；
4. 目标客户的系统面比上游更宽：Windows / Linux / macOS × amd64 / arm64，Linux 还要覆盖 RockyLinux 7+ 与 Ubuntu 22.04+，并且要区分「支持 librados」与「不支持 librados」两种构建。

## 2. 仓库职责与协作规则

### 2.1 两个本地目录

| 目录 | 角色 | 远端 | 现状（2026-12-14） |
|---|---|---|---|
| `juicefs/` | **官方仓的只读镜像**，只用来取上游代码与 tag | `origin=juicedata/juicefs`（另有 `fork` remote 指本人仓库） | 浅克隆（`.git/shallow` 4 条），`main` = `70fc585`，落后 `origin/main` **134** 个提交 |
| `juicefs-v1.3.0/` | **定制仓工作区**（本人 fork 的 `qos` 分支 worktree） | `fork=taylor840326/juicefs`，分支 `qos` | HEAD `b94be3c`，基线 `v1.3.0` = `30190ca` |

### 2.2 规则

| 编号 | 规则 |
|---|---|
| R1 | `juicefs/` 只允许 `fetch` / `diff` / `grep` / `ls-tree` 等只读操作；**不在其中提交、不建分支、不改工作区文件**。 |
| R2 | 所有定制代码、需求与架构文档都进 `juicefs-v1.3.0/`（`qos` 分支），文档放 `docs/zh_cn/qos/`，按 `01`…`NN` 编号并在 `README.md` 索引里登记（与既有 01–06 一致）。 |
| R3 | 需求/方案文档先行：功能改动前先在 `docs/zh_cn/qos/` 落盘需求与设计，再动代码。 |
| R4 | 提交流程沿用既有约定：在 `juicefs-v1.3.0/` 提交后 `git push fork qos`；提交信息用 `feat(qos):` / `docs(qos):` / `fix(qos):` 前缀。 |
| R5 | 上游代码只通过 tag（或 `origin/main`）进入定制仓，**不允许从 `juicefs/` 的工作区拷贝文件**，以免带进未提交的本地改动。 |
| R6 | 控制面（`qosd` / `qosctl`）不在本仓，也不在本工作区；接口变化通过 `qosd` 独立仓库的文档与 `pkg/qos` 的协议常量对齐。 |

### 2.3 同步关系

```
juicedata/juicefs (上游)
        │  fetch --depth=1 refs/tags/<tag>
        ▼
juicefs/ (本地只读镜像, main)
        │  diff / apply / rebase 基线
        ▼
taylor840326/juicefs : qos  (定制分支, 需求 + 代码 + 文档)
        │  push tag
        ▼
GitHub Actions ──► Release 产物（二进制矩阵, 见第 5 节）
```

## 3. 版本升级（新 tag 适配）

### 3.1 上游版本现状

| tag | 发布时间 | 相对 `v1.3.0` 的规模 |
|---|---|---|
| `v1.3.1` | 2025-12-02 | 未取样 |
| `v1.3.3` | 2026-08-07 | 未取样 |
| `v1.3.4` | 2026-10-22 | 77 文件，`+1417 / -366` |
| `v1.4.0` | 2026-07-06 | — |
| `v1.4.1` | 2026-07-30 | — |
| `v1.4.2` | 2026-10-22 | **429 文件，`+50772 / -10618`** |

`v1.4.x` 是一次大版本重构（`cmd/mount_unix.go` 单文件 `+282/-…`，`pkg/meta/interface.go` `+95/-…`），`v1.3.4` 是 `v1.3.x` 的收尾补丁（77 文件）。

### 3.2 定制分支的改动面

`qos` 分支相对基线（`v1.3.0`，rebase 后等价于 `v1.3.4`）：**36 个文件，`+5134 / -4`**，其中 26 个代码文件：

- 新增：`pkg/qos/*`（9 个文件）、`pkg/vfs/qos.go`、`pkg/vfs/qos_policy.go`、`cmd/qos.go`、`docs/zh_cn/qos/*`
- 改动：`cmd/flags.go`、`cmd/main.go`、`cmd/mount.go`、`cmd/mount_unix.go`、`Makefile`、`pkg/meta/interface.go`、`pkg/vfs/{handle,internal,vfs,vfs_unix,vfs_test}.go`

上游 `v1.4.2` **没有** `pkg/qos`，也**没有**任何 `qos-*` 命令行参数（`git grep qos-bandwidth v1.4.2 -- cmd/` 无结果）。所以 QoS 是纯增量：新增文件不会冲突，冲突只可能出现在上表那几个共享文件里。

### 3.3 适配实测（2026-12-14）

把 `git diff v1.3.0..qos`（5465 行补丁）用 `git apply --3way` 打到两个上游 tag 上：

| 目标 tag | 应用结果 | 冲突 | 编译/测试 |
|---|---|---|---|
| `v1.3.4`（**已升级**，2026-12-14） | `git rebase v1.3.4` 重放 **19 个提交，零冲突**（与 3-way 补丁 35/35 干净一致） | 0 | macOS arm64 编译 14.6s；`juicefs version` = `1.3.4+unknown`；`mount --help` 有 14 个 `--qos-*` 参数；`go test ./pkg/qos` ok 5.248s |
| `v1.4.2`（未升级） | 32/35 干净 | `pkg/vfs/handle.go` 1 处、`pkg/vfs/internal.go` 1 处、`pkg/vfs/vfs.go` 3 处，共 **5 个 hunk** | 未验证（需先解冲突） |

> 踩坑（已踩过一次）：定制仓原为**浅克隆**，`v1.3.4` 的提交对象在场但**没有父链**——此时 `git rebase v1.3.4` 会把 `v1.3.0` 之前的提交误判为待重放提交并报 add/add 冲突。正确做法是先 `git fetch --unshallow fork`（实测 78s）把历史接上，再 rebase。

`v1.4.2` 的冲突都不是语义冲突，而是上游在同一位置改了：
- `newFileHandle(inode, length, flags, tierID uint8)`（上游新增分层参数）vs 我们加的 `scope *qos.Scope` → 合并签名即可；
- `pkg/vfs/internal.go` 的 import 块；
- `pkg/vfs/vfs.go` 里 `doUnlink` 被上游重构、以及两处 `newFileHandle` 调用点。

结论：**升级 `v1.3.4` 是近乎零成本的（补丁干净 + 编译测试通过）；升级 `v1.4.x` 是可控的小改造（5 个小 hunk + 编译适配），但需要一轮完整回归。**

### 3.4 升级流程（固定动作）

| 编号 | 步骤 | 命令要点 |
|---|---|---|
| U1 | 在官方镜像仓取目标 tag | `git -C juicefs fetch --depth=1 origin refs/tags/vX.Y.Z:refs/tags/vX.Y.Z`；若定制仓是浅克隆，先 `git fetch --unshallow fork` 再接 tag，否则 rebase 会误判提交 |
| U2 | 量化上游改动 | `git -C juicefs diff --shortstat v1.3.0 vX.Y.Z`，并针对第 3.2 节的 26 个文件单独 `diff --stat` |
| U3 | 量化补丁冲突 | 建临时 worktree 检出目标 tag，`git apply --3way <patch>`，统计 `UU` 文件与 hunk |
| U4 | 解冲突 | 以「上游结构 + QoS 语义」为准；签名类冲突合并参数，调用点补参数 |
| U5 | 编译 + 单测 | `go build .`、`go test ./pkg/qos`、`go vet ./pkg/qos` |
| U6 | 端到端回归 | 复用测试 kit：`qosd.sh start` → `mount.sh` → `test.sh`（10 项）→ `shared-test.sh` |
| U7 | 更新文档 | 本文件「适配实测」表补一行；`WORKSPACE.md` 的基线号更新 |
| U8 | 出包 | 见第 4、5 节；升级后的包必须在目标系统矩阵上验过 |

### 3.5 分支策略（待决）

两种做法需要二选一，本文暂不锁定：

- **A. rebase**：`qos` 分支 rebase 到新 tag，历史线性、差异干净，适合频繁小步升级；
- **B. merge**：保留 `v1.3.0 → v1.3.4 → v1.4.2` 的合并点，回溯方便，但历史分叉。

> 建议：`v1.3.x` 内部用 rebase；跨大版本（`v1.4.x`）用 merge 并打 `qos-v1.4.2.1` 这类记录点，便于二分开销。

## 4. 发布流水线（tag → CI → Release）

### 4.1 现状（实测）

定制仓继承上游的 `.github/workflows/release.yml`（70 行）：

- 触发条件：`on: push: tags: - v*`
- runner：`ubuntu-22.04`
- 关键步骤：`setup-go(oldstable)` → `setup-java(8, GPG)` → `checkout` → 写 `.release-env`（`GITHUB_TOKEN=${{secrets.GH_PERSONAL_ACCESS_TOKEN}}`）→ `make release` → 构建 Java SDK 并 `mvn deploy`
- `make release` 实际是：`docker run --rm --privileged -v /var/run/docker.sock … juicedata/golang-cross:latest release --rm-dist`（即 goreleaser 跑在 Juicedata 自建交叉编译镜像里）

fork（`taylor840326/juicefs`）侧事实：

| 项 | 实测结果 |
|---|---|
| Actions 开关 | `enabled=true`，`allowed_actions=all` |
| 已注册 workflow | **0** |
| 仓库 secret | **0** |
| 历史 workflow run | **0** |
| 仓库已有 tag | 上游 tag 已被 fork 带过来（`v1.4.2`、`v1.4.1`、`v1.4.0`、`v1.3.4`、`v1.3.3`、`v1.3.1`…） |
| `.github/workflows/*.yml` 文件 | 在 `main` 上存在（`release.yml` = `4c50baaa`，另有 chaos/coverage/compile 等十余个） |
| **推送 `v1.3.4-qos` tag 后的实测**（2026-12-14） | **0 个 run 被触发**：`actions/workflows.total_count = 0`、`actions/runs.total_count = 0` |

结论：

1. **注册前 tag 推送不会触发任何流水线**——虽然 `release.yml` 的触发条件（`push tags: v*`）满足、Actions 也是开着的，但该仓库**一个 workflow 都没注册**（文件在、注册数 0，`v1.3.4-qos` 推送后 0 个 run 可作证）。GitHub 对 fork 继承来的 workflow 不做注册，需要一次「重新启用 Actions」或「向默认分支推送」才会注册。**已验证的注册方法**：`PUT /repos/{owner}/{repo}/actions/permissions {"enabled":false}` 再 `{"enabled":true}`，注册立刻从 0 变 **40**（其中 33 个被 GitHub 自动标记 `disabled_fork`，6 个 `active`：`check-doc.yaml`、`dependency-review.yml`、`lance-resolver-fixture-drift.yml`、`mutate-test-sdk.yml`、`mutate-test.yml`、`release.yml`；这些活跃项分别限定 `main` 分支路径、PR 或 release 事件，不会在普通 tag 推送时乱跑）；
2. **注册后 tag 推送确实会触发**：用一个临时 tag `v1.3.4-qos-triggertest` 实测，`release` workflow 立即被拉起（run `49237336606`），跑到 `goreleaser release` 步骤时人工取消（无 secret 无法发布。取消后临时 tag 已删除）。这说明「tag → CI」这条链路本身是通的，缺的只是发布配置；
3. 注册之后也**必然失败**：缺 `GH_PERSONAL_ACCESS_TOKEN`、`MAVEN_GPG_PRIVATE_KEY`、`OSSRH_USERNAME` / `OSSRH_TOKEN`、`MAVEN_GPG_PASSPHRASE` 五类 secret；`make release` 还依赖 `juicedata/golang-cross` 镜像（Docker Hub 上 public，`is_private=false`，但由第三方维护、随时可能变更）与 privileged docker-in-docker；
4. **复用上游 tag 名不会触发**：`v1.4.2` 等 tag 已在 fork 上存在，`git push fork v1.4.2` 不会产生新的 tag push 事件。要出包必须用**新的 tag 名**（见 4.4）；
5. Java SDK（`juicefs-hadoop-1.4.2.jar`，203 MB）与 Maven Central 发布是上游发行链路的一部分，与我们的二进制需求无关，应当从定制流水线里去掉。

### 4.2 目标

fork 自有的发布流水线：**不依赖上游 secret 与上游镜像**，tag 一推即出全矩阵二进制 + `checksums.txt`，产物可在目标系统上直接验证。

### 4.3 功能需求

| 编号 | 需求 | 说明 |
|---|---|---|
| F1 | tag 触发 | `push` 名形如 `v*` 的新 tag 自动触发；tag 名规则见 4.4。**前置条件：workflow 已注册**（2026-12-14 已通过启停 Actions 完成注册，40 个 workflow 可见） |
| F2 | 产物矩阵 | 第 5 节的 8 个产物全部产出，缺一即失败 |
| F3 | 校验文件 | 生成 `checksums.txt`（sha256），随 Release 一起发布 |
| F4 | Release 说明 | 自动生成 changelog（提交范围 = 上一个 tag..当前 tag） |
| F5 | 可重复构建 | 固定工具链镜像（按 digest 引用）与 Go 版本，同一 tag 重跑产物一致 |
| F6 | 幂等 | 同名 Release 重复触发不覆盖已发布资产（或显式覆盖需人工确认） |
| F7 | 手动触发 | 支持 `workflow_dispatch` 补发指定 tag（CI 失败后不必造新 tag） |
| F8 | 失败可见 | 构建失败在 Actions 页面可见且有明确失败步骤；不静默降级 |
| F9 | 不发无关产物 | 不构建/不发布 Java SDK jar 与 Maven 包（除非另行决策） |
| F10 | 与上游解耦 | workflow 里不出现 `juicedata/*` 的 secret；镜像若借用公共镜像需记录来源与版本 |

### 4.4 tag 命名（待决，倾向方案）

| 方案 | 例 | 优点 | 缺点 |
|---|---|---|---|
| A | `v1.3.4-qos.1` | 语义清晰：上游版本 + 定制序号；排序正确 | 与上游 tag 空间重叠时需注意 |
| B | `qos-v1.3.4.1` | 完全避开 `v*` 触发冲突 | 需要单独的 `on: push: tags: qos-v*` 规则 |
| C | `v1.3.4+ceph` 等 | 表达变体 | `+` 在部分工具链（goreleaser/semver）里语义特殊，不推荐 |

> **已定（2026-12-14）：采用方案 A 的简化形式 `v<upstream>-qos`，首个 tag 为 `v1.3.4-qos`**；同一上游基线如需重发，再递增为 `v1.3.4-qos.2`。

### 4.5 实现路径（建议）

0. 确认 workflow 已注册（`actions/workflows.total_count > 0`；为 0 时启停一次 Actions）；新增的 workflow 文件进入默认分支后自动注册；
1. 新增 `.github/workflows/release-qos.yml`，**不改上游 `release.yml`**（上游文件保持可跟随，降低 rebase 冲突）；
2. 用官方 `goreleaser/goreleaser-action` + 自建 build 镜像（内含 mingw、osxcross、aarch64 musl 交叉工具链、ceph 客户端库），镜像按 digest 固定；
3. ceph 变体单独 job（需要 Ceph 客户端库与 glibc 基线容器，见 5.3）；
4. `softprops/action-gh-release` 上传全部产物 + checksums；
5. 冒烟验证 job：在 `rockylinux:7` / `ubuntu:22.04` 容器里跑 `juicefs version`（FUSE 挂载另见 5.5）。

## 5. 二进制矩阵

### 5.1 上游现状（`v1.4.2` Release 资产实测）

| 资产 | 说明 |
|---|---|
| `juicefs-1.4.2-darwin-amd64.tar.gz` | macOS Intel |
| `juicefs-1.4.2-darwin-arm64.tar.gz` | macOS Apple Silicon |
| `juicefs-1.4.2-linux-amd64.tar.gz` | Linux x86_64，musl 静态链接 |
| `juicefs-1.4.2-linux-arm64.tar.gz` | Linux aarch64，musl 静态链接 |
| `juicefs-1.4.2-windows-amd64.tar.gz` / `.zip` | Windows x86_64 |
| `juicefs-hadoop-1.4.2.jar` | Java SDK（203 MB） |
| `checksums.txt` | sha256 |

`.goreleaser.yml` 的 build id 只有 5 个：`juicefs-windows-amd64`、`juicefs-darwin-amd64`、`juicefs-darwin-arm64`、`juicefs-linux-amd64`、`juicefs-linux-arm64`。**没有 windows-arm64，也没有 ceph 变体。**

### 5.2 目标矩阵（8 个产物）

| 编号 | OS | 架构 | 变体 | 产物名 |
|---|---|---|---|---|
| B1 | darwin | amd64 | 标准 | `juicefs-<ver>-darwin-amd64.tar.gz` |
| B2 | darwin | arm64 | 标准 | `juicefs-<ver>-darwin-arm64.tar.gz` |
| B3 | windows | amd64 | 标准（WinFsp） | `juicefs-<ver>-windows-amd64.zip` |
| B4 | windows | arm64 | 标准（WinFsp） | `juicefs-<ver>-windows-arm64.zip` |
| B5 | linux | amd64 | 标准（静态 musl） | `juicefs-<ver>-linux-amd64.tar.gz` |
| B6 | linux | arm64 | 标准（静态 musl） | `juicefs-<ver>-linux-arm64.tar.gz` |
| B7 | linux | amd64 | **ceph（librados）** | `juicefs-<ver>-linux-amd64-ceph.tar.gz` |
| B8 | linux | arm64 | **ceph（librados）** | `juicefs-<ver>-linux-arm64-ceph.tar.gz` |

### 5.3 兼容性约束

| 维度 | 结论 | 依据 |
|---|---|---|
| RockyLinux 7+ / Ubuntu 22.04+ 通用 | 标准 Linux 包用 **musl 静态链接**，不依赖 glibc，两者都能跑 | 上游 `linux-amd64/arm64` 的 `-linkmode external -extldflags '-static'` + `musl-gcc` |
| ceph 变体不能静态 | 必须动态链接 `librados` / `librbd`（cgo，`go build -tags ceph`，`pkg/object/ceph.go`，`go-ceph v0.18.0`） | `Makefile` 的 `juicefs.ceph` 目标；`go.mod` |
| ceph 变体的 glibc 基线 | 在**最低基线**（Rocky 7，glibc 2.17）构建，可上跑 Ubuntu 22.04（glibc 2.35）；反向不行。因此两个发行版共用一份 x86_64 ceph 包，但目标机必须装 Ceph 客户端库（`librados.so.2` / `librbd.so.1`） | glibc 向后兼容规则 |
| aarch64 的 ceph 构建环境 | Rocky 7 aarch64 + el7 的 Ceph 客户端包可用性、与 `go-ceph v0.18.0` 的 API 基线是否匹配，**需 PoC 验证** | 待验证 |
| windows-arm64 | 上游只出 amd64；需要 arm64 的 mingw 工具链（llvm-mingw）+ WinFsp 的 arm64 头文件。`hack/winfsp_headers/` 目前是 amd64 版本 | 仓库现状 |
| Go 版本 | `v1.3.0` 声明 `go 1.21.0`，`v1.4.2` 声明 `go 1.25.0`；CI 的 `oldstable` 需随基线调整 | `go.mod` |

### 5.4 产物命名与内容

- 包内包含：`juicefs` 可执行文件、`README`（安装与挂载示例）、`LICENSE`；
- ceph 变体包名带 `-ceph` 后缀，并在包内 `README` 标注「运行时需要 Ceph 客户端库，构建基线 glibc 2.17」；
- 版本号：二进制 `juicefs version` 必须输出 `<upstream 版本>+<revision>`，定制版本号体现在 tag 与包名上，不污染上游版本字段。

### 5.5 验证方式

| 编号 | 验证 | 环境 |
|---|---|---|
| V1 | `juicefs version` 正常输出 | 每个产物在对应 OS/arch 上 |
| V2 | `juicefs mount --help` 含全部 `--qos-*` 参数 | 全平台 |
| V3 | 静态包在 **RockyLinux 7** 与 **Ubuntu 22.04** 容器里 `version` 可执行 | `rockylinux:7`、`ubuntu:22.04` 容器 |
| V4 | ceph 包能 `mount ceph://…` 或 `juicefs objbench` 打通 RADOS | 有 Ceph 集群与客户端库的机器 |
| V5 | FUSE 实际挂载读写 | 需 `/dev/fuse`（容器内 `--device /dev/fuse --cap-add SYS_ADMIN`） |
| V6 | Windows 挂载（WinFsp） | Windows amd64 / arm64 实机或 VM |

## 6. 非功能需求

| 编号 | 需求 |
|---|---|
| N1 | 全矩阵构建时间 < 60 分钟（GitHub 免费额度内，超出需说明） |
| N2 | 单个产物 < 60 MB（压缩后；上游 `v1.4.2` 为 36–41 MB） |
| N3 | 构建可重复：同一 tag + 同一工具链镜像 digest → 产物一致（至少 sha256 稳定） |
| N4 | Release 资产保留策略：至少保留最近 5 个定制版本，旧版本不删 |
| N5 | CI 失败不阻塞 `qos` 分支开发（发布流水线与日常构建分离） |
| N6 | 文档同步：矩阵或流程变更必须同时更新本文件与 `README.md` 索引 |

## 7. 验收标准

| 编号 | 验收条件 |
|---|---|
| AC1 | `juicefs/` 时刻能与上游对齐：`git -C juicefs fetch --tags` 后能看到上游全部 tag，且工作区无本地提交 |
| AC2 | 一个新 tag 推送到 fork 后，Release 自动产出 B1–B8 共 8 个产物 + `checksums.txt` |
| AC3 | 在 RockyLinux 7 与 Ubuntu 22.04 上，标准 Linux 包 `juicefs version` 均成功 |
| AC4 | ceph 包在装了 Ceph 客户端库的机器上 `juicefs version` 成功，并能以 `ceph://` 为后端完成一次读写 |
| AC5 | Windows amd64 与 arm64 包在 WinFsp 环境里能挂载并读写 |
| AC6 | macOS amd64 / arm64 包能挂载（macFUSE） |
| AC7 | 升级到 `v1.3.4` 后：补丁零冲突、编译通过、`go test ./pkg/qos` 通过、端到端 kit 10/10 |
| AC8 | 升级到 `v1.4.2` 后：冲突全部解决、编译通过、`go test ./pkg/qos` 通过、kit 10/10 |
| AC9 | 发布流程不引用任何 `juicedata/*` secret；工具链镜像来源与版本写在 workflow 注释里 |
| AC10 | 任一产物缺失或冒烟失败时，Release job 失败（不发布半成品） |

## 8. 范围外

- 向上游提 PR、把 QoS 合入社区版；
- LoongArch / riscv64 / FreeBSD 等上游已支持但我们不要求的架构；
- Docker 镜像发布（当前只有二进制需求）；
- 替换上游 `release.yml`（保留上游文件，另建 `release-qos.yml`）。

## 9. 待决问题

| 编号 | 问题 | 倾向 | 影响 |
|---|---|---|---|
| Q1 | tag 命名方案（4.4） | **已定：`v1.3.4-qos`（方案 A 简化形式）** | 触发规则与产物命名 |
| Q2 | 升级目标：先 `v1.3.4` 还是直接 `v1.4.2` | **已定：先 `v1.3.4`（已完成，tag `v1.3.4-qos`）**，`v1.4.x` 另行排期 | 排期 |
| Q3 | rebase 还是 merge（3.5） | `v1.3.x` rebase、跨大版本 merge | 历史形态 |
| Q4 | Java SDK jar 是否继续发布 | 不发布 | 体积与 Maven 凭证 |
| Q5 | windows-arm64 是否本期交付 | **已交付**（`windows-11-arm` runner + MSYS2 CLANGARM64 实测构建成功） | 矩阵 B4 |
| Q6 | ceph 变体的 arm64 构建环境 | **已交付**（`ubuntu-22.04-arm` 装 `librados-dev/librbd-dev`，ceph 17.2.9） | 矩阵 B8 |
| Q7 | 构建镜像自建还是用公共镜像 | 暂用公共镜像 `ghcr.io/goreleaser/goreleaser-cross:v1.24.0`（仅 darwin 交叉编译 job 使用，版本在 workflow 注释与 env 中固定）；后续可改为自建并固定 digest | F5/F10 |

## 10. 附录：本文数据的复现命令

```bash
export PATH="/opt/homebrew/bin:$PATH"
WS=/Users/taylor/KubernetesProjects/Deepseek/dsh/os/juicefs-workspace

# 上游 tag 与版本规模
git -C $WS/juicefs ls-remote --tags origin
git -C $WS/juicefs fetch --depth=1 origin refs/tags/v1.3.4:refs/tags/v1.3.4 refs/tags/v1.4.2:refs/tags/v1.4.2
git -C $WS/juicefs diff --shortstat v1.3.0 v1.3.4
git -C $WS/juicefs diff --shortstat v1.3.0 v1.4.2

# 定制分支改动面
git -C $WS/juicefs-v1.3.0 diff --stat v1.3.0..qos

# 补丁适配实测（临时 worktree，用完删掉）
git -C $WS/juicefs diff v1.3.0..qos > /tmp/qos.patch
git -C $WS/juicefs worktree add --detach $WS/.probe/v142 v1.4.2
git -C $WS/.probe/v142 apply --3way /tmp/qos.patch ; git -C $WS/.probe/v142 status --short | grep '^UU'

# 上游 release 流水线
gh api repos/taylor840326/juicefs/actions/permissions
gh api repos/taylor840326/juicefs/actions/workflows --jq '.total_count'
gh api repos/taylor840326/juicefs/actions/secrets   --jq '.total_count'
gh release view v1.4.2 --repo juicedata/juicefs --json assets --jq '.assets[].name'
```


## 11. 实施记录与发布结果（2026-12-14）

### 11.1 已落地的流水线：`.github/workflows/release-qos.yml`

- **触发**：`push` tag `v*-qos*`（非默认分支上的 workflow 文件在 tag push 时同样会触发并自动注册，已实测）；不依赖任何 `juicedata/*` secret，只用仓库自带 `GITHUB_TOKEN`（`permissions: contents: write`）。
- **可用 runner 实测**：本账号可用 `ubuntu-22.04`、`ubuntu-22.04-arm`、`windows-2022`、`windows-11-arm`；**GitHub 托管 macOS runner 均不可用**（`macos-14` 立即 cancelled、0 steps；`macos-13`/`macos-15`/`macos-latest` 永久 queued 十几分钟无 runner）。
- **job 设计**：
  - `build-linux`（matrix 4 项）：`ubuntu-22.04`/`ubuntu-22.04-arm` × 静态 musl（`musl-tools` + `-linkmode external -extldflags '-static'`）/ ceph 变体（`apt install librados-dev librbd-dev`，ceph 17.2.9，`-tags ceph`，动态链接 `librados.so.2`/`librbd.so.1`，用 `ldd | grep -E 'librados|librbd'` 自检）。
  - `build-darwin`：`ubuntu-22.04` 上 `docker run --entrypoint bash -e CGO_ENABLED=1 -v "$PWD:/src" -w /src ghcr.io/goreleaser/goreleaser-cross:v1.24.0`，容器内 `GOOS=darwin GOARCH=arm64 CC=oa64-clang` / `GOARCH=amd64 CC=o64-clang`，必须 `-buildvcs=false`（否则 `error obtaining VCS status: exit status 128`）；产物在打包前改名为 `juicefs`。
  - `build-windows`（matrix 2 项）：`windows-2022` + `msys2/setup-msys2@v2` `msystem: MINGW64` `install: mingw-w64-x86_64-gcc`（`CC=gcc`）；`windows-11-arm` + `msystem: CLANGARM64` `install: mingw-w64-clang-aarch64-clang`（`CC=clang`）；构建 shell 为 `msys2 {0}`，必须 `export CGO_CFLAGS="-I$(cygpath -m "$PWD/hack/winfsp_headers")"`（cgofuse cgo 直接 `#include <fuse_common.h>`；用 `cygpath -m` 得 `D:/a/...` 正斜杠）。
  - `release`：`download-artifact@v4`（`merge-multiple: true`）→ `sha256sum * > checksums.txt` → 生成说明 → 若同名 Release 已存在则 `gh release upload --clobber`，否则 `gh release create`；随后 `gh release edit --title --notes-file --draft=false` 保证**非草稿发布且说明同步**；`gh` 命令均带 `-R "$GITHUB_REPOSITORY"`（否则报 `not a git repository`）。
- **产物命名**：`VERSION=${GITHUB_REF_NAME#v}` 后去掉 `-qos` 后缀（`${BASE%%-qos*}`），与上游命名对齐：`juicefs-1.3.4-linux-amd64.tar.gz` 等 8 个包 + `checksums.txt`。
- **打包内容**：Linux/macOS tar 含 `juicefs`、`LICENSE`、`README.md`；Windows zip 含 `juicefs.exe`、`LICENSE`、`README.md`。

### 11.2 实测结果

| 项 | 结果 |
|---|---|
| 首次完整端到端运行 | run `49246730214`（tag `v1.3.4-qos` → `qos` 分支提交 `ad0e7cda`）：8 个 job **全部成功** |
| 各 job 耗时 | linux-amd64 41s、linux-arm64 1m3s、linux-amd64-ceph 2m15s、linux-arm64-ceph 2m1s、windows-amd64 2m43s、windows-arm64 5m18s、darwin(osxcross) 7m4s、publish 11s |
| Release | `https://github.com/taylor840326/juicefs/releases/tag/v1.3.4-qos`，非草稿（`isDraft=false`），9 个资产（8 包 + `checksums.txt`） |
| 抽样验证 | `darwin-arm64` 包下载解压后 `file` = Mach-O 64-bit executable arm64、`./juicefs version` = `1.3.4+2026-12-14.ad0e7cd`；`checksums.txt` 对 darwin-arm64 / linux-amd64-ceph / windows-arm64 校验 `OK`；linux-amd64-ceph tar 内含 `juicefs LICENSE README.md`；windows-arm64 zip 内含 `juicefs.exe LICENSE README.md` |
| 旧的首轮手工发布 | 已删除 5 个带 `-qos-` 的旧资产，避免同一 Release 混两套命名 |

### 11.3 尚未验证（需目标环境）

- V3：静态 Linux 包在 `rockylinux:7` / `ubuntu:22.04` 容器里跑 `juicefs version`（本机未做容器实测）。
- V4：ceph 变体在有 Ceph 集群与客户端库的机器上 `ceph://` 实际读写（仅在 CI 里检查了动态链接与 `version`）。
- V6：Windows amd64/arm64 在 WinFsp 实机上的挂载读写。
- V2 抽检：本机 darwin-arm64 已验 `mount --help | grep qos-` = 14 个参数；其余平台未逐一抽检。

### 11.4 后续发布操作

```bash
# 在 qos 分支提交后，打新 tag 并推送即自动出 8 个包并发布 Release：
git tag -a v1.3.4-qos.2 -m "..." && git push fork v1.3.4-qos.2
# 重发同一个 tag：删除并重推 tag（只有 tag push 事件会触发；workflow_dispatch 需默认分支有该文件）
git push fork :refs/tags/v1.3.4-qos && git tag -fa v1.3.4-qos -m "..." && git push fork v1.3.4-qos
```


## 12. Docker 镜像（2026-12-14 新增）

- **目标**：与官方 `juicedata/mount:ce-*` 同款的客户端镜像，推送到 Docker Hub `taylor840326/mount:ce-v1.3.4-qos`（`linux/amd64` + `linux/arm64`）。
- **Dockerfile**：官方 `juicedata/juicefs-csi-driver@66a66f3` 的 `docker/ce.juicefs.Dockerfile` 固化在 `hack/docker/ce.juicefs.Dockerfile`（多阶段：`golang:1.25-bookworm` 编译 juicefs → `debian:bookworm-slim` 运行环境 + fuse3 + 工具 + ceph/gluster/fdb 运行库 + kubectl v1.14.8，`/bin/mount.juicefs` 软链）。**编译改为双架构统一 `make juicefs`（静态标准版）**：实测官方发布镜像 `juicedata/mount:ce-v1.3.1` 的 juicefs 是 `not a dynamic executable`；而按 Dockerfile 原样 amd64 走 `make juicefs.all` 得到的动态链接 librados/libfdb 版本，在 Apple Silicon 的 x86 模拟下 `juicefs version` 直接 SIGSEGV（官方静态镜像正常），存在跨环境兼容风险，故默认静态编译；如需 ceph/fdb/gluster 支持可改回 `make juicefs.all`。
- **流水线**：`.github/workflows/docker-qos.yml`，与 release-qos 一样由 `push` tag `v*-qos*` 触发；用 `docker/setup-qemu-action` + `setup-buildx-action` 构建双架构，`docker/login-action` 用仓库 secret `DOCKERHUB_USERNAME` / `DOCKERHUB_TOKEN` 登录，`build-push-action@v6` 推送；tag 名 = `ce-${GITHUB_REF_NAME}`（即 `ce-v1.3.4-qos`）；源码构建参数 `JUICEFS_REPO_URL=https://github.com/taylor840326/juicefs`、`JUICEFS_REPO_BRANCH=qos`、`JUICEFS_REPO_REF=${GITHUB_REF_NAME}`。
- **本机验证（arm64 单架构，OrbStack）**：用同一 Dockerfile + 上述 build args 构建成功；镜像内 `juicefs version` = `1.3.4+2026-12-14.ad0e7cda`，`juicefs mount --help | grep -c -- --qos-` = 14，`fuse3 3.14.0` 已装，`/bin/mount.juicefs` 软链存在；镜像大小 349MB。
- **最终交付（2026-12-14 18:50，run `49260900021` 成功，tag `v1.3.4-qos` → commit `62f17237`）**：
  - Docker Hub 仓库 `taylor840326/mount`（public），tag `ce-v1.3.4-qos`，index digest `sha256:5514ccab46af6aaca0c68cde1fbb187d082ffa6dbbc8628ae10b73fb32ce784c`，平台 `linux/amd64`（`sha256:79255fec…`）、`linux/arm64`（`sha256:416a6fd6…`）。
  - fork Actions secrets 已配置 `DOCKERHUB_USERNAME=taylor840326`、`DOCKERHUB_TOKEN`（Docker Hub PAT，Read & Write）。
  - 拉取实测（本机 OrbStack，arm64 原生 + amd64 模拟）：两平台 `juicefs version` 均为 `1.3.4+2026-12-14.62f17237`，`juicefs mount --help | grep -c -- --qos-` = 14；`ldd` 仅见 libc/vdso（动态链接库只有 glibc，不再依赖 librados/libfdb），amd64 在模拟下正常启动。
  - 代价：GitHub Actions 上 arm64 走 QEMU 编译，整条 docker-qos 流水线约 47 分钟（可考虑后续改用 `ubuntu-24.04-arm` runner 原生编译）。

- **前置条件（已完成）**：fork 仓库 Actions secrets 已添加 `DOCKERHUB_USERNAME`（`taylor840326`）与 `DOCKERHUB_TOKEN`（Docker Hub Access Token，Read & Write）；之后重推 tag `v1.3.4-qos`（`git tag -f -a v1.3.4-qos <commit> && git push fork :refs/tags/v1.3.4-qos && git push fork v1.3.4-qos`）即触发。
