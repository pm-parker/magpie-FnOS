# Magpie for 飞牛 fnOS

把 [Magpie](https://github.com/yetone/magpie)（OpenAI 兼容 AI 网关：100+ 供应商、路由、故障转移、密钥管理、用量统计）打包为**原生飞牛 fnOS 应用**——不用 Docker。

## 它是怎么工作的

```
浏览器 ──> fnOS 统一网关 (https://<nas>/app/magpie)
              │ 校验 NAS 登录态（飞牛账号）
              │ 注入 X-Trim-Userid / X-Trim-Isadmin / X-Trim-Username
              ▼
           Unix socket ${TRIM_APPDEST}/app.sock
              ▼
           magpie web --gateway（一个进程，两个角色）
              ├─ 页面: socket 上，fnos 签入（MAGPIE_WEB_SIGN_IN=fnos）
              └─ 网关: 127.0.0.1:3425（OpenAI 兼容 API，供 NAS 上的
                 Claude Code / Codex / CLI 等用）
```

- **免 key 打开**：NAS 的管理员从桌面打开应用即已登录——fnOS 网关校验过飞牛账号，页面信任它（socket 只有网关能拨，包外进程不可写）。普通 fnOS 用户被拒绝（401），magpie 的页面本就只有管理员用。
- **数据不丢**：全部状态（供应商密钥、路由、用量 SQLite、日志）落在应用数据目录 `@appdata`（脚本把 `XDG_CONFIG_HOME` 等指过去），升级保留，卸载时可选保留或删除（卸载向导的开关）。
- **无 root 运行**：`config/privilege` 声明 `run-as=package`（专用 magpie 用户），符合上架要求。
- **双架构**：一个包带 `app/bin/amd64/magpie` 和 `app/bin/arm64/magpie`（`platform=all`），启动脚本按 `TRIM_SYS_ARCH` 选。fpk 内是 `app/bin`，装到 NAS 后即 `target/bin`（`target` 指向 `@appcenter` 安装目录的软链）——两处说的是同一份二进制。

## 从源码构建

开发机（任何能跑 Go 1.25+ 的 x86_64/aarch64 Linux/macOS）：

```bash
# 1. 装 fnpack（打 .fpk 的工具）并导入签名证书
#    从 https://developer.fnnas.com 下载 fnpack，
#    开发者中心用 CSR 换证书后：
#    fnpack cert import -key developer.key -crt developer.crt

# 2. 构建双架构 .fpk（交叉编译，无需真机）
fnos/build.sh                    # 签名的正式包 → fnos/dist/*.fpk
fnos/build.sh --nosign           # 本地调试包（不能上架）
fnos/build.sh --arch amd64       # 只构建一个架构（快速试验）

# 3. 装到 NAS
scp fnos/dist/magpie_*.fpk nas:
ssh nas 'sudo appcenter-cli install-fpk magpie_*.fpk'
```

版本号自动取 `git describe`，写进 manifest。

## 包结构

```
fnos/magpie/
├── manifest               # 元数据（platform=all, ctl_stop=true）
├── ICON.PNG / ICON_256.PNG
├── app/ui/config          # 桌面入口：统一网关 /app/magpie → app.sock
│   └── images/            # 入口图标 64/256
├── app/bin/{amd64,arm64}/magpie      # 构建产物（build.sh 放入；装后为 target/bin）
├── cmd/
│   ├── main               # start/stop/status；选架构、设 XDG、起 web --gateway
│   ├── upgrade_init       # 升级前停进程（幂等）
│   ├── upgrade_callback   # 无需迁移：magpie 自己读旧数据
│   └── uninstall_init     # 停进程；按向导选择删/留 @appdata
├── config/privilege       # run-as=package（magpie 用户）
├── config/resource        # {}（数据放私有 @appdata，不开共享目录）
└── wizard/uninstall       # 卸载时问是否保留数据
```

## fnOS 侧的改动（相对上游 magpie）

都在 `internal/gui/web_fnos.go`（新增）与其测试 `web_fnos_test.go`：

- **`MAGPIE_WEB_SIGN_IN=fnos`**：页面信任 fnOS 网关注入的头。只接受 `X-Trim-Isadmin: true`、非空 uid/name，且**只在 Unix socket 上**（`MAGPIE_WEB_SOCKET`）——TCP 端口上谁都能伪造头，所以 socket 是硬前置。每个头只认一个值，防伪造的双值头。设置 cookie 时给 `Secure; HttpOnly; SameSite=Lax`。
- **`MAGPIE_WEB_PREFIX=/app/magpie`**：请求进来剥掉前缀、出去（重定向、boot.js 的 `base`）补回前缀——页面在网关的子路径下原样工作。前缀外一律 404。
- `boot.js` 多了 `"base"` 字段，页面把所有 `/api` 请求发到 `<base>/api` 下。
- `printWeb`/`StartWeb` 在 socket 模式打印 socket 路径与提示，不打印 key 链接（fnos 模式不走 key），也不自动开浏览器。
- artifacts 链接（`ArtifactsAt`）在 `MAGPIE_PUBLIC_URL` 下补上网关前缀。

上游的 LazyCat（懒猫微服）接入保持原样；两者互不干扰（靠各自的环境变量区分）。

### 飞牛上的 Agent 发现与接入（`internal/agent/fnos.go`）

magpie 的 Agents 页在飞牛上多了一组：**同机安装的 Agent 类应用**，和 WSL 那组一个机制（每个应用一个实例）。目前认 `trim.hermes`（Hermes Agent）和 `picoclaw`（PicoClaw），靠 `/var/apps/<app>` 存在 + `/vol*/@appdata` 或 `@apphome` 下它的配置目录。

**为什么不是一键 Connect**：飞牛每个应用是独立系统用户，配置目录 `0700`。magpie（`magpie` 用户）读不到也写不了 Hermes 的 `config.yaml`——这是飞牛的隔离模型，不是 bug。所以接入方式是：

1. Agents 页 Hermes 行有一个 **Launch 方块**（复制按钮），展开后 "In trim.hermes's terminal" 显示四条命令（Hermes 自己的 `config set`，和它交互式 `hermes model` 为自定义端点写的是同一组键）：
   ```
   hermes config set model.provider custom && hermes config set model.base_url http://127.0.0.1:3425/v1 && hermes config set model.api_key magpie-hermes && hermes config set model.default magpie/<模型>
   ```
   key 是 `TokenFor("hermes")`——网关按 agent 名归档用量；模型取目录里的第一个。
2. 用户在飞牛 **Hermes 应用页面自带的终端**里粘贴（那里 `hermes` 在 PATH）。Hermes 的 `config set` 会把 key 存成 `${HERMES_MODEL_API_KEY}` 引用写进 `.env`——而飞牛 Hermes 的 wrapper 启动时只**合并** `.env` 不覆盖（真机验证过：追加的行重启后保留）。
3. 页面上的 Connect 按钮仍会出现，点击弹对话框解释原因并给同一个复制按钮（`explainFnos`），服务端 `Connect()` 返回 `FnosOtherUserError`（含命令），不会是裸 `permission denied`。

**注意**：飞牛版 Hermes 0.23.2 的 `config.yaml` 是 **JSON**（`_managed_by: trim.hermes`），没有 upstream 的 `providers.*` 节，也没有 `hermes model set` 子命令——所以 magpie 对 upstream Hermes 的 `hermesPut` 在这里不适用，fnOS 走它自己的 `config set` 路径。

如果管理员把 `magpie` 用户加进了 `trim.hermes` 组且目录给了组写权限，`fnosWritable` 会识别，Connect 就直接写文件——和普通 agent 一样。

## 升级方式（重要）

**飞牛版没有自动升级**——不是关掉，是不存在：Settings → About 不渲染那 11 行（Update 按钮、自动更新、检查间隔、通道、自动下载、自动重启、下载源、更新源、webhook），头部没有 Update 胶囊，`/api/update` 轮询循环每分钟空转不请求 GitHub，`magpie update` CLI 报错指向应用中心。Version 行只显示版本号 + 一句 "由飞牛应用中心更新"。

**只走 fpk，禁止 magpie 自更新。** 包内二进制由 `fnpack build` 生成并带上 fnOS 登录态（`MAGPIE_WEB_SIGN_IN=fnos`）；上游发布的二进制不认识这个值，替换后会在启动时直接退出：

```
magpie: MAGPIE_WEB_SIGN_IN is "fnos"; it takes lazycat, or nothing for the key alone
```

所以包内 magpie 已把自更新全部关掉（`FnosApp()` 守卫）：

| 入口 | 行为 |
|---|---|
| 后台定时检查/自动下载 | 不再发生 |
| 页面 → 设置 → 检查更新 | 只显示新版本号 + 「用应用中心的 fpk 升级」提示 |
| 页面 → 升级按钮 / `POST /api/update/install` | 拒绝，不换二进制不重启 |
| SSH `magpie update` | 报错并指路 fpk |

升级步骤：`fnos/build.sh` 出新包 → 应用中心「安装/升级」选新 `.fpk`（或 `appcenter-cli install-fpk`）。数据在 `@appdata`，升级不丢。

**版本号必须递增，否则应用中心当已安装直接跳过**（`[Info]Application [magpie] is installed.`，什么都不做）。`build.sh` 从 `git describe` 推导：落在 tag 上就是 tag 的 `x.y.z`；在 tag 之上有 fnOS 提交则是 `x.y.z-N`（N = tag 之后的提交数，fnpack 接受 `x.y.z-r`）。构建后校验 `manifest` 的 `version` 已改，没改就中止——一个仍叫 `0.1.0` 的包谁也升不上去。

**如果已经被旧版自更新搞坏**（应用无法启动）：重新安装一次当前 `.fpk` 即可——升级会把 `app/bin/<arch>/magpie` 换回包内版本，配置和密钥不动。

## 用起来之后

- 桌面打开 Magpie → 配置供应商、路由，一切存在 NAS 上。
- SSH 到 NAS 上，任何工具都能用本机网关：
  `export ANTHROPIC_BASE_URL=http://127.0.0.1:3425`（magpie 会为各 CLI 生成集成命令，页面上有）。

### 网络与远程访问

安装/设置向导里可选 **API 网关监听范围**（存 `@appconf/gateway-listen`，改后应用自动重启）：

| 档位 | 监听 | 谁能用 |
|---|---|---|
| 仅本机（默认） | `127.0.0.1:3425` | NAS 本机上的工具（Claude Code、Codex 等） |
| 局域网 | `0.0.0.0:3425` | 局域网内的其他设备 |

选了局域网后，远程请求还要过 magpie 自己的认证：在页面 → 设置 → 网络与共享打开**「共享到局域网」**（自动生成网关密钥），调用方带 `Authorization: Bearer <网关密钥>`。缺 key 的局域网请求会被 401 拒绝（这是 magpie 内建的安全模型，fnOS 包不绕过它）。

**管理页面 vs API 端口，两条链路分开记：**

- **管理页面**：始终走飞牛统一网关 `/app/magpie`（fnOS 登录态鉴权）。所以 **fn Connect / DDNS 远程打开桌面 → 点 Magpie 图标，天然可用**，无需任何配置。
- **API 端口 (3425)**：fn Connect 和 fnOS 的 DDNS **只代理网页流量，不转发任意 TCP 端口**。外面的设备要用 API，三选一：
  1. **Tailscale**（推荐）：NAS 和外网设备组网后调 `http://<NAS的tailnet IP>:3425`；在 magpie 的 allow list 里加 tailnet 网段，或开「共享到局域网」+ key
  2. **SSH 隧道**：`ssh -L 3425:127.0.0.1:3425 user@nas`，外面照常调 `http://127.0.0.1:3425`
  3. **反向代理 + DDNS + HTTPS**：fnOS 上用 Nginx/Lucky 把 `https://api.你的域名/v1` 反代到 `127.0.0.1:3425`（走这条必须开「共享到局域网」+ key，因为代理进来的请求被视为远程）

## 踩过的坑（避免重犯）

**FastFlowLM 不是飞牛上能接入的模型源，不要再把它加回来。** 12-09 曾把应用中心的 FastFlowLM 包当成一个「本地推理服务」接进来：预设 `flm`（`localhost:52625`）、Providers 页的发现条、拒连时的「去应用中心启动」提示。真机（8845HS，Phoenix NPU `aie2p`）上探明的事实是：

- `/var/apps/FastFlowLM/cmd/main` 的 `start|stop|status` 全部 `exit 0`，什么都不做；manifest `ctl_stop = false`、`checkport = false`、没有桌面入口。它是一个**安装器包**，`service-setup` 只负责装 `.deb`、铺 XRT runtime 和 udev 规则，然后 `systemctl restart ai_manager.service`。应用中心里它**没有「启动」按钮**，不存在「启动 FastFlowLM」这个动作。
- `flm serve` 没有任何常驻机制：没有 `flm.service`，`ai_manager` 的二进制里只有一个 `IsFastFlowLMInstalled` 探测，不拉起 serve。所以 52625 端口默认没人监听——`connection refused` 是常态，不是故障。
- 它自带的 56 个 xclbin **全部是 `-NPU2`（8 列）**，没有 `aie2p`（5 列）的；`model_list.json` 里 `supported_platforms: ["aie2p"]` 指的是模型能跑的平台，不是说编译产物匹配。即使手动起了 serve，加载也一律失败（`DRM_IOCTL_AMDXNA_CREATE_HWCTX IOCTL failed (-22)`，dmesg `Invalid num_col 8`）。
- 它由系统 AI 栈管理，用户既不能启停，也不该由 magpie 去引导用户启停。

所以飞牛版**不做 FLM 的自动发现、不弹导入条、不写引导文案**；上游的 `flm` 预设如以后合进来，也只保留预设本身，不在飞牛上主动推。magpie 的规则是「拉取模型列表失败就不改任何状态」，一张坏掉的 provider 卡会把旧列表里的几十个模型永久挂在选择器里——接入一个永远走不通的源，代价是持续误导。

**fnOS 的环境变量名以真机为准，不要凭印象。** 真机 `install_init` 里 `env | grep TRIM_` 给出的完整集合是：
`TRIM_APPDEST / TRIM_APPDEST_VOL / TRIM_APPNAME / TRIM_APPVER / TRIM_APP_STATUS / TRIM_DATA_ACCESSIBLE_PATHS / TRIM_DATA_SHARE_PATHS / TRIM_GID / TRIM_GROUPNAME / TRIM_KERNEL_VERSION / TRIM_PKGETC / TRIM_PKGHOME / TRIM_PKGINST_TEMP_DIR / TRIM_PKGMETA / TRIM_PKGTMP / TRIM_PKGVAR / TRIM_RUN_GID / TRIM_RUN_GROUPNAME / TRIM_RUN_UID / TRIM_RUN_USERNAME / TRIM_SERVICE_PORT / TRIM_SYS_ARCH / TRIM_TEMP_LOGFILE / TRIM_UID / TRIM_USERNAME`。

**配置目录是 `TRIM_PKGETC`，没有 `TRIM_APPCONF`。** 曾因用了 `TRIM_APPCONF` + `set -u`，脚本在第一行就以「unbound variable」退出 1，没来得及写 `TRIM_TEMP_LOGFILE`，应用中心因此只显示「执行脚本出错且原因未知」（错误码 10238、text 为空）并回滚安装。

**生命周期脚本不要用 `set -u`**，每个变量给默认值，`install_callback` / `config_callback` 一律 `exit 0`——真正的失败留给 `cmd/main start` 报告，那时才有完整的日志可看。

排查方法：`install_init` 里 `env | grep -E '^(TRIM_|wizard_)' > /tmp/x.env` 打出来看。
