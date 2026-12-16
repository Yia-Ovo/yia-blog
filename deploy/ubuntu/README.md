# Ubuntu 24.04 首次部署

资源方案面向 x86_64 / 1 核 / 1 GB / 20 GB 服务器。已有 Nginx、Docker 和其他应用时，不能当空机重装。自动首次安装仅支持唯一、由 nginx.service 管理、使用 /etc/nginx/nginx.conf 且在 http 中直接包含 conf.d/*.conf 的 Nginx；自定义配置或多个 master 会在创建博客资源前停止，须针对现有实例单独部署。脚本只新增博客自己的目录、容器和站点，默认先通过 SSH 隧道验收。

## 运行布局

| 组件 | 地址 | 管理方式 |
| --- | --- | --- |
| 博客前端与 API 代理 | `127.0.0.1:18080` | 原 Nginx 新增 `/etc/nginx/conf.d/yia-blog.conf` |
| Go 后端 | `127.0.0.1:8081` | `yia-blog.service`，非 root 用户 |
| MySQL 8.4 | `127.0.0.1:13306` | `yia-blog-mysql`，独立数据卷 |
| Redis 7.4 | `127.0.0.1:16379` | `yia-blog-redis`，独立数据卷 |

数据库容器使用 host 网络，并由数据库自身明确绑定 `127.0.0.1`，不发布 Docker 端口、不改 Docker 的网络配置。Nginx 原有的 80 端口站点保留。Go 的 `server.http_host` 在本模板中是 loopback；旧配置不填该字段时仍沿用监听全部网卡的行为。

MySQL buffer pool 64 MiB、容器内存上限 320 MiB；Redis 数据上限 32 MiB、容器上限 96 MiB；Go `GOMEMLIMIT=96MiB`、systemd 上限 176 MiB。它们不是实际常驻内存保证，数据库初始化和 AOF 重写会有峰值。已有约 476 MiB 可用内存和 1 GiB swap，只适合先小流量试运行；持续换页、OOM 或影响原服务时应升级到至少 2 GB。脚本不创建新 swap、不停止其他应用。

## 1. 本机构建与上传

在项目根目录用 PowerShell 执行：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\build-release.ps1
```

本机需已有 Go、Node/npm 和 Python 3。脚本执行前端类型检查与生产构建、编译三个 Linux amd64 Go 二进制，然后按固定 Linux 权限打包：目录及二进制 0755，普通文件 0644。只复制明确列出的部署模板及构建产物，不复制本地配置、数据库、面试资料、`.git` 或 `node_modules`。Go 源码测试与 `go vet ./...` 是独立发布检查，不由构建脚本代替。

在本机仓库根目录的 Git Bash 上传最新发布包（不是服务器 SSH 终端），将 your-server.example.com 替换为自己的服务器地址：

```bash
prep=.review-commit-prep/2026-09-13-deploy
release=$(tr -d '\r\n' < "$prep/latest-release.txt")
scp "$prep/$release.tar.gz" "$prep/$release.tar.gz.sha256" root@your-server.example.com:/root/
```

构建自当前工作区，尚未提交的部署代码也包含在包内；`SOURCE.json` 记录基础 commit 和来源状态，不能把它视为完全等同于该 commit。`SHA256SUMS` 校验包内所有文件。

## 2. 服务器预检和首次安装

继续使用已登录的服务器 SSH 终端。把下面 `release=` 的值替换为上传包的完整名字，去掉 `.tar.gz`：

```bash
cd /root
release=yia-blog-YYYYMMDD-HHMMSS-linux-amd64
sha256sum -c "$release.tar.gz.sha256"
test ! -e "$release" && tar --no-same-owner -xzf "$release.tar.gz"
cd "$release"
bash deploy/ubuntu/install.sh --check
```

预检成功后再执行：

```bash
bash deploy/ubuntu/install.sh --install
```

安装只对全新博客实例有效。发现同名账号、目录、容器、数据卷或占用端口时停止。镜像下载、MySQL 初始化、内存限制或 Nginx 校验失败时，保留状态用于诊断；不要删除数据卷或把脚本改成强制覆盖后重跑。

[nginx-preflight.py](nginx-preflight.py) 将 systemd MainPID、唯一 master、可执行文件、默认启动参数与配置树绑定起来。首次预检只输出进程信息和配置指纹，不输出原站点配置。新增博客配置后，确认它确实被加载、原配置指纹及实例未变化，再向同一 master 发送 HUP；不会通过另一个 service 的重载命令间接选取实例。自定义 -c/-p、额外全局参数、非默认编译路径和无法可靠读取的状态均拒绝自动安装。Python 3 单测可在源码仓库根目录运行：`python deploy/ubuntu/test-nginx-preflight.py`；它模拟进程与命令结果，不操作真实 Nginx。

安装时会生成随机 MySQL/Redis 密码及两套独立 JWT 密钥，只保存在服务器 `/etc/yia-blog/`。不需要把密码发到聊天或写入 Git。数据库结构由 [空库 SQL](../../blog-server/migrations/20260913_initial_schema.sql) 初始化；该 SQL 已包含旧迁移，**不要随后再执行旧增量迁移**。首次初始化失败后，Docker 对已有数据目录不会自动重放 SQL，须先诊断具体状态。

角色治理的两张新表不由首次安装器自动创建。发布包携带 `migrations/20261214_add_admin_roles.sql`、`migrations/20261214_merge_admin_roles.sql` 与 `migrations/README.md`。按迁移说明手工创建治理结构并明确绑定唯一所有者；若存在旧内容编辑或评论审核账号，在维护窗口中完成带审计的角色合并和旧令牌撤销，再验收登录。新版本仅保留系统所有者与普通管理员。已有数据库不能重跑空库 SQL，也不能把包内所有 SQL 逐个执行；空库没有旧2/3账号时无需转换。

应用数据库账号仅保留 `SELECT/INSERT/UPDATE/DELETE` 权限。MySQL root 客户端配置位于宿主受保护的 secrets 目录，仅挂载进数据库容器；应用进程不获得 root 密码。Redis 使用 AOF 和 `noeviction`，因其还存储在线令牌及黑名单，不能随意按 LRU 淘汰认证数据；达到上限时需要处理容量。

## 3. 创建首位管理员并检查

```bash
bash /srv/yia-blog/current/deploy/ubuntu/bootstrap-admin.sh
bash /srv/yia-blog/current/deploy/ubuntu/check.sh
```

按提示输入账号和两次密码，输入密码不回显。密码使用 12–20 字符，建议英文大小写、数字、符号组合，并用密码管理器保存。上限与现有登录接口一致。工具只接受本机数据库地址，并在 MySQL 命名锁内检查全部管理员；任何管理员存在（包括软删除）都拒绝再次初始化，不能用它重置密码。领域层继续负责 bcrypt、超管角色和启用状态，不新增公开初始化 API。

空库顺序为：初始化六张业务表 → 执行角色治理增量 → bootstrap 创建首位 role=0 账号 → 只读盘点真实账号 ID → 按 `migrations/README.md` 明确插入 `system_ownership` 的唯一归属行并核对单行结果 → 登录验收。归属缺失或不匹配时 role=0 账号登录会拒绝；`check.sh` 成功不能替代此检查。已有多个旧超管时先由站点所有者明确归属，不自动降级或选择最小 ID。

检查输出应显示四个博客端口均为 `127.0.0.1`、两个容器健康、Go 服务 active，以及 devcheck 的数据库、Redis、前端代理与 CORS 通过。devcheck 是只读检查，不能代替登录、发布、评论审核等业务验收。

## 4. 本机打开 SSH 隧道

在本机新开一个 Git Bash，保持窗口运行：

```bash
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:14173:127.0.0.1:18080 root@your-server.example.com
```

浏览器访问 [本机博客入口](http://127.0.0.1:14173/)。浏览器到本机是 HTTP，跨公网的隧道由 SSH 加密。不要先把 8081、13306、16379 或 18080 放到公网。

验收顺序：管理员登录 → 新建分类 → 保存文章草稿 → 预览并发布 → 无痕窗口公开阅读 → 刷新文章深链接 → 评论和审核。记录 `free -h` 和 `check.sh` 中的内存、OOM、重启次数；只重启 `yia-blog.service` 验证恢复，不为测试重启整台共用服务器。

当前模板未配置公网入口或 TLS。隧道验收通过后，再依据域名或 IP 证书方案配置受信任 HTTPS、修改 CORS 来源并单独验证公网入口。不能将“本机隧道能打开”记成“互联网已上线”。

## 登录与注册的入口限流

Nginx 模板对以下 **POST** 请求按原始连接 IP 做基础限流，配置只在博客的 `/api/` 入口生效：

| 请求 | 持续速率 | 短时突发 |
| --- | --- | --- |
| `/api/blog/v1/user/login`、`/api/blog/v1/admin/login` | 同 IP 共用每分钟 10 次 | 空桶可立即放行 5 次（1 次正常请求 + burst 4） |
| `/api/blog/v1/user/register` | 同 IP 独立每分钟 3 次 | 空桶可立即放行 3 次（1 次正常请求 + burst 2） |

这是按时间逐步恢复额度的漏桶限流，并非每个整分钟统一清零。所有登录尝试均计数，不区分成功失败；突发内立即转发，超出额度直接返回 HTTP `429`、JSON 提示和 `Retry-After: 20`，不在 Nginx 中排队等待。OPTIONS 预检、GET 和普通文章 API 不消耗这些额度。规范化 URI 的尾斜杠也会计数；客户端应直接使用无尾斜杠的标准接口，避免后端重定向产生额外请求。

限流身份使用 Ubuntu 标准 Nginx 的 realip 模块提供的 `$realip_remote_addr`，即原始 TCP 连接地址；不信任客户端任意填写的 X-Forwarded-For，即使共用宿主在 http 层配置了 real_ip，也不会据其替换后的 IP 划分额度。自编译 Nginx 需包含 `--with-http_realip_module`。同一 NAT 出口的用户会共享额度；SSH 隧道验收时用户均表现为回环连接，走 CDN/其他反向代理时则按该代理连接地址共享，接入它们前应单独设计并验证可信代理策略。

`map` 与 `limit_req_zone` 必须留在 http 上下文（Ubuntu 默认 `conf.d/*.conf` 的位置），不能只复制 server 块。未来公网 HTTPS 站点应复用这组映射、zone 和 API 限流指令，并在修改后对实际运行的同一 master 配置执行语法检查及重载；此模板仅提供 `127.0.0.1:18080` 回环入口；公网 HTTPS 需要另行配置和验收。此防护仅覆盖该 Nginx 入口，后端 `8081` 必须保持回环绑定和防火墙限制，不能直连公网。基础 IP 限流不等于验证码、账号锁定或分布式攻击防护。

回归验证在本机有 Docker 和 Python 3 时，从源码仓库根目录执行（测试脚本不随生产发布包分发）：先自行准备官方镜像 `docker pull nginx:1.26-alpine`，再运行 `python deploy/ubuntu/test-nginx-rate-limit.py`。脚本在自动删除、`--network none` 且不发布端口的容器中加载实际模板，使用假的上游验证语法、代理头、预检免计数、两个桶、尾斜杠/规范化路径、伪造 XFF、429 和额度恢复；不连接真实后端、数据库或已有容器。

## 5. 更新与回退

`install.sh` 不用于升级。后续更新应先备份 MySQL 和配置，再上传一个新版本到 `/srv/yia-blog/releases/`。确认迁移兼容性后，切换 `current` 链接并仅重启博客；不重新生成密钥、不重新执行空库 SQL、不重建数据卷。数据库不兼容变更不能仅靠切换二进制回退。

角色合并版本回退还需检查权限兼容性：较旧程序可能按原始role=0认可多个超管；已审计转换为role=1的旧2/3账号，也不会因切回旧程序自动恢复原分类。应先在部署锁内暂停管理员入口，盘点所有者、角色、审计与令牌版本，并确定账号处置和会话撤销方案；不自动反向分配角色、不删除治理表，也不直接用旧备份覆盖新增业务数据。

首次安装需要暂时停止博客后端和数据库时（所有数据保留）：

```bash
systemctl disable --now yia-blog.service
docker stop yia-blog-redis yia-blog-mysql
```

只在这些服务和容器确为本次安装产物时执行。此操作不会撤下 Nginx 静态前端；需要撤下整个站点时，先确认实际配置路径和对应 master，备份并移出博客 include，再校验该实例配置并重载同一 master。多实例服务器不能直接套用默认配置路径或 nginx.service；不要对现有安装重跑首次安装脚本。不要使用 `docker system prune`、`docker volume prune` 或删除 `/var/lib/docker`；这些会影响原有服务或数据。

手动数据库备份示例（在服务器 root 终端执行）：

```bash
install -d -m 0700 /var/backups/yia-blog
umask 077
set -o pipefail
docker exec yia-blog-mysql mysqldump --defaults-extra-file=/run/secrets/mysql-client.cnf --single-transaction --no-tablespaces --set-gtid-purged=OFF yia_blog | gzip > "/var/backups/yia-blog/mysql-$(date +%Y%m%d-%H%M%S).sql.gz"
```

确认命令退出码为 0，并把备份和 `/etc/yia-blog/` 的加密备份保存到另一处受控位置。小说可先用一个分类、每章一篇 Markdown 文章、单独的目录文章；发布前先存草稿，章节 `sort` 设为递增编号。管理员内部备注仅用于后台管理，不映射到公开作者签名。

## 头像文件的备份与迁移

头像保存在 `storage.avatar_dir`；新生产模板明确使用 `/var/lib/yia-blog/uploads/avatars`，位于服务账号已有可写范围内，独立于 release/current。更换版本不删除此目录。备份和恢复账号数据时，同时备份/恢复头像目录，并保留 yia-blog 服务账号的读取权限；只有 MySQL 备份不足以恢复上传图片。

Nginx 模板上传上限为 6 MiB，包含 5 MiB 图片和 multipart 开销；后端仍独立限制单文件 5 MiB、4096 边长和 400 万像素。已部署实例需在自己的 Nginx 配置中对齐并校验实际运行实例的配置后重载同一 master；修改模板不会自动更新既有实例。
## 文章图片的备份与迁移

文章图片配置键为 `storage.article_image_dir`，生产模板使用 `/var/lib/yia-blog/uploads/articles`，位于服务账号可写范围内；目录由首次上传自动创建。已有部署应在私有配置的 storage 中补上这一绝对路径，避免默认相对目录跟随 release 变化。升级和回滚保留上传目录，不依赖 Git 或发布包携带图片。

数据库备份必须同时配套头像与文章图片目录，建议备份完整 `/var/lib/yia-blog/uploads/` 并保留服务账号权限。上传图片在文章发布前即可凭链接访问，当前没有孤立文件自动清理。浏览器本机暂存不等于服务器备份；上传图片在发布文章前即可凭链接读取。

## 每日一致性备份

[backup.py](backup.py) 配合 [服务](yia-blog-backup.service) 和 [定时器](yia-blog-backup.timer)，每天北京时间 04:15 执行，保留最近 7 份成功快照；主机关机错过的任务会在恢复运行后补跑。此任务是服务器本机备份，仍需把加密副本保存到另一台设备或受控存储，不能把同机副本当作整机灾备。

脚本要求已有健康的博客和 MySQL 容器、Python 3.11+、GNU tar、curl。它只在读取数据库、上传文件和必要配置的快照期间暂停 Go，随后恢复并检查 `/ping`，再压缩校验。期间静态页面正常，API 会短暂不可用；MySQL、Redis、Nginx 不停。不要同时直接修改数据库或上传目录；部署应共用 `/run/yia-blog-deploy.lock`，证书续期共用 `/run/yia-blog-acme/renew.lock`。

快照保存在 `/var/backups/yia-blog/daily/<UTC时间_随机值>/snapshot.tar.gz`，目录 0700、文件 0600，含业务数据库 SQL、完整 uploads 目录、受保护配置包和哈希清单。配置包含 `/etc/yia-blog/`、支持的 Nginx 配置文件、博客服务/定时器及续期辅助脚本；包含密钥，不能上传 Git 或放到网站公开目录。Redis 的缓存、在线令牌和黑名单不导出；release 程序不重复打包，恢复时另行准备对应版本。

保护策略：预检失败不停止后端；进程异常会在 `finally` 尝试恢复，systemd 的 `ExecStopPost` 根据本任务标记再次补偿，不会无条件启动原本停机的服务。新快照完成哈希验证并发布后才清理超出数量的本方案成功目录；陌生目录、失败的 `.partial` 和之前的一次性备份不会被清理。遇失败或磁盘压力，需要检查这些保留的失败产物，不能批量删除整个备份目录。归档校验不等于数据库恢复演练，首次启用和重要结构变更后应另做隔离恢复。

新安装时，从已审核的发布目录执行以下命令；如果已有同名脚本/unit，先比较版本，不要直接覆盖：

```bash
install -d -m 0700 /var/backups/yia-blog
install -d -m 0755 /usr/local/libexec
install -m 0700 deploy/ubuntu/backup.py /usr/local/libexec/yia-blog-backup.py
install -m 0644 deploy/ubuntu/yia-blog-backup.service /etc/systemd/system/
install -m 0644 deploy/ubuntu/yia-blog-backup.timer /etc/systemd/system/
python3 /usr/local/libexec/yia-blog-backup.py --check
systemd-analyze verify /etc/systemd/system/yia-blog-backup.service /etc/systemd/system/yia-blog-backup.timer
systemctl daemon-reload
systemctl start yia-blog-backup.service
# 先确认本次成功并完成隔离恢复验收，再启用每日任务。
systemctl enable --now yia-blog-backup.timer
```

查看结果和下次运行时间：

```bash
systemctl list-timers yia-blog-backup.timer --all
systemctl show yia-blog-backup.service -p Result -p ExecMainStatus
journalctl -u yia-blog-backup.service -n 30 --no-pager
```

只在日志出现 `BACKUP_OK`、退出码为 0 且该目录有 `success.json` 时视为成功；`RECOVERY_OK` 仅表示恢复检查，不代表备份成功。这里只记录 systemd 失败状态，没有接入邮件等外部告警。

当前容量边界：业务 SQL 512 MiB、上传文件 1 GiB、配置 128 MiB，目录条目最多 50000；超出边界需先调整容量和备份窗口，不能静默跳过文件。恢复应先在隔离库验证 SQL 与图片哈希，再维护窗口内恢复业务库和配套上传目录；不要自动恢复 Redis 中的旧登录状态。模拟回归命令：`python -B deploy/ubuntu/test-backup.py`，不连接真实服务。
