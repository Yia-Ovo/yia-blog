# Yia 博客前端

页面、主题、组件和交互修改前，先读 [前端规范](FRONTEND_GUIDE.md) 与 [贡献说明](../CONTRIBUTING.md)；本机另有 `CLAUDE.md` 时同时遵循项目协作指南。前端规范沿用 2026-12-05 用户确认的设计基线，设计、代码提交和线上发布状态分别记录。

React 19 + TypeScript + Vite + React Router，使用 Go 后端的 `/api/blog/v1` 接口。包括文章与小说阅读、标题搜索与分类筛选、账号与写作、图片及 Markdown 导入、草稿恢复、评论审核、多语言与每日外观、天气和一言、技术资讯与 GitHub 项目，以及授权管理员 AI 助手。私有资料、共享记录和电脑桥接仍由后端核验身份及权限。

## 安装与运行

需要 Node.js 22.12+。从仓库根目录执行：

```bash
cd blog-web
npm ci --ignore-scripts
npm run dev
```

开发地址为 [http://127.0.0.1:5173](http://127.0.0.1:5173)。默认代理 `/api` 到 `http://127.0.0.1:8081`；后端需要已有数据库结构、Redis 和完整本地配置。不会自动初始化数据、迁移数据库或创建管理员。

需要修改接口地址时，将 [.env.example](.env.example) 复制为 `.env.local` 再编辑；本地配置不会提交。`API_PROXY_TARGET` 只由开发/预览服务器读取；浏览器采用 `VITE_API_BASE_URL`，默认同源路径 `/api/blog/v1`。前端环境变量中不能放 JWT 密钥或数据库密码。

后端 CORS 会校验实际 Origin，即使使用 Vite 代理也需允许当前前端来源。将以下字段合入已有后端配置，保留其他字段，修改后重启后端：

```yaml
gin:
  cors:
    allow_origins:
      - http://127.0.0.1:5173
      - http://localhost:5173
      - http://127.0.0.1:4173
      - http://localhost:4173
    allow_methods: [GET, POST, OPTIONS]
    allow_headers: [Content-Type, Authorization, Admin-Authorization]
```

Origin 是精确匹配，不含尾斜杠；生产部署需配置生产来源。2026-09-11 曾为本机配置增补以上四个来源和管理员头，这是历史联调记录；新环境仍需检查自己的配置并在修改后重启后端。

后端基础启动见 [根目录开发运行](../README.md#开发运行)。只读预检命令在 `blog-server/` 执行：`go run ./cmd/devcheck -frontend http://127.0.0.1:4173`，使用开发模式时将端口改为 5173。

## 页面与协议

| 页面 | 路径 | 接口权限 |
|---|---|---|
| 首页 / 搜索 / 分类 | `/` | 公开 |
| 小说目录 | `/novels` | 公开 |
| 技术资讯 | `/news` | 公开只读 |
| 数据看板 | `/dashboard` | 公开公告；问答与服务监控仍为占位 |
| 阅读 / 评论 | `/articles/:id` | 阅读公开，评论操作需用户登录 |
| 用户登录 / 注册 | `/login`、`/register` | 公开 |
| 我的文章 / 写作 | `/me/articles`、`/write/new`、`/write/:id` | 用户 Authorization |
| 管理员登录 | `/admin/login` | 公开登录入口 |
| 管理文章 / 编辑 | `/admin/articles`、`/admin/articles/new`、`/admin/articles/:id/edit` | Admin-Authorization |
| 评论审核 | `/admin/comments` | 管理员 |
| 分类管理 | `/admin/categories` | 超级管理员 |
| AI 助手 | `/admin/ai` | 管理员；私有资料、共享记录与电脑桥接另受超管及资料权限限制 |

- 用户和管理员的令牌分别保存在当前标签页的 sessionStorage 中。公开请求不带令牌，权限失效只清理对应身份；旧失败响应不能清掉后续新登录。
- HTTP 200 仍可能是业务失败，必须检查信封 code。前端不使用 err_msg。
- 编辑从受保护的详情入口加载，提交完整可编辑字段；status、sort、is_top、comment_status 的 0 不能丢失。管理列表没有正文，不能从列表行直接拼发布请求。
- 路由通过 React Router 的 data router 管理，编辑器使用 useBlocker 和 beforeunload 保护未保存内容；保存中阻止离开，成功后再跳转列表。登出也会检查编辑器是否允许离开。保存请求使登录过期时，已打开的编辑器保留输入并禁用保存，提示先复制内容再重新登录；新的私有页面仍需要鉴权。
- React 状态通过 useSyncExternalStore 订阅不可变会话快照；useResource 取消旧请求并屏蔽陈旧结果，useMutation 防止重复提交及离开页面后的旧响应副作用。
- 评论列表实际返回 `{list,total}`，不同于文章/分类/管理员审核的 PageResult；查询使用 articleID/page/size。
- 审核提交原列表中的 expected_content/expected_status，发生冲突后刷新并重新查看，不能自动以新正文重试旧决定。
- Markdown 经 DOMPurify 和 URL 协议校验后渲染；评论按普通文本展示。
- 点赞与撤回点赞是两个明确动作，不凭本地标记声称知道持久化的“已点赞”状态。点赞需要后端 comment_like 迁移，见 [迁移目录](../blog-server/migrations/README.md)。

## 检查与构建

```bash
npm test
npm run build
npm run preview
```

`build` 先运行 `tsc --noEmit` 再生成 `dist/`。`package-lock.json` 已生成，应与前端代码一起提交；后续用 `npm ci --ignore-scripts` 复现安装。测试环境在 jsdom 中保留 Node 的 AbortController/AbortSignal，与 Node 24 的原生 Fetch/Request 配套，不替换路由或取消逻辑。

生产部署需将 `dist/` 发布到静态服务器，为 `/api` 配置反向代理，并对前端页面路径使用 `try_files $uri $uri/ /index.html` 或等效回退；API 路径不能回退成 index.html。Vite preview 仅用于本地预览。

截至 2026-12-08，已提交的前端候选通过 34 个测试文件、324 项测试，以及 TypeScript 检查和生产构建。该验证不包含仍暂停的首屏优化试验，也不等同于真机或线上验收。

发布状态（2026-12-08）：V1.5 模型菜单、滚动、登录固定窗口与按钮细调已随 `yia-blog-20261208-070620-linux-amd64` 上线。22 份资源、6 个页面入口、匿名 API 与服务器回环健康核验通过；真实账号发送和真机画面仍需单独验收。首屏提速仍暂停，此次发布不代表完成性能优化。

首版历史测试（2026-09-11）：19 项覆盖双令牌隔离、业务错误、陈旧请求失效、零值查询、完整文章更新、审核快照、Markdown 注入防护，以及 React StrictMode 下的请求取消、登录切换、未保存提示、保存中阻止导航、保存失败/登录过期保留正文和管理员权限校验。

首版历史联调（2026-09-11）：当时类型检查、19 项测试、构建与夹具验证通过，另完成 9 组浏览器、18 组 API/数据库检查及桌面/移动端核对；本机 MySQL/Redis/Go 与 4173 代理可用，迁移及临时记录清理完成。随机 jti 修复经过两身份各 3 次同秒重登录与旧令牌兼容检查。这些结果描述当时的环境，不代表新环境或后续版本已经验收。

## 版本与文件范围

首版历史提交：React 与 lockfile 为 `1453c50`，配套 JWT 同秒重登录修复为 `9a0ce12`，只读联调预检工具为 `608b78a`。

前端源码、测试、构建配置、`.env.example` 和 `package-lock.json` 纳入版本控制；依赖目录 `node_modules`、构建产物 `dist` 以及本地环境文件由前端 `.gitignore` 排除。安装依赖使用 `npm ci --ignore-scripts`，可复现 lockfile 中的版本。

## 历史交付（2026-10-06）

当时四语言、每日主题、头像与文章图片、草稿恢复及 Markdown 导入已上线，117 项测试、类型检查和构建通过；导入另经过本地及公网桌面/手机验收。19 项和 117 项均为历史数字，最新已提交候选的验证见上文。本机恢复记录只存在当前浏览器，主动保存的文章草稿写入服务器；图片与数据库需单独备份，业务正文不会自动翻译。

## AI 发现与 GitHub 项目（2026-12-02 已上线）

`/news` 为公开只读栏目，调用 `/api/blog/v1/news/list`，每页固定 15 条。默认 `view=focus` 展示 AI 模型、工具和教程；`view=projects` 展示 GitHub 项目；`view=all` 保留按时间排列的全部动态，旧 topic/page 书签继续使用这一视图。

| 参数 | 可用值 | 作用 |
| --- | --- | --- |
| `topic` | `go`、`ai`、`engineering` | 按主题筛选，可省略 |
| `family` | `claude`、`openai`、`google`、`open-source`、`bytedance`、`black-forest` | 按来源方向筛选，可省略 |
| `category` | `text`、`image`、`video`、`audio`、`tool`、`tutorial`、`project`、`new-project` | 按内容分类筛选，可省略 |
| `page` | `1`—`1000` | 页码，默认 1 |

当前声明 18 个固定来源：Go、OpenAI 资讯及两种 SDK 发布、GitHub Engineering、Kubernetes、Cloudflare、两个官方 YouTube 频道、Antigravity、DeepMind、Anthropic、Hugging Face、ByteDance Seed、Black Forest Labs，以及三个 GitHub 项目查询。社区文章和项目标注实际出处，来源方向不代表厂商公告或 GitHub 推荐。

服务启动恢复 JSON 快照并立即采集，随后每小时更新。多数来源读取 RSS/Atom；Anthropic、Seed、BFL 解析官方列表内带真实日期的卡片；YouTube 读取频道 Atom。Domain 校验来源、URL、日期和技术范围，最多保留每来源 30 条。某源失败时保留旧内容和成功时间。页面访问和刷新仅读快照，后台每 5 分钟重新读取列表，不触发上游抓取。采集循环按单服务实例运行，不写博客文章表；Seed 首页仅提供最新更新卡片。

GitHub 官方 Search API 固定查询近 30 天活跃、累计 Star 超过 100 的 AI/Go 项目，以及近 90 天创建、Star 超过 20 的 AI 新项目，各最多 15 条。筛选后按 URL 去重，项目按累计 Star 排序。卡片展示主要语言、`pushed_at` 更新日期及仓库/releases 页入口；不自动读取完整 README 或执行仓库代码，不声称是官方 Trending 或每日涨星。SDK 版本更新可在全部动态查看。

内容支持多标签，同一教程可属于视频和教程。精选按内容类型、发布用语、摘要和时间整理，关注权重仅在最近 21 天生效。部分已整理条目有中文导读，原题和摘要可展开，未知条目保留原文。没有全网搜索、付费 AI 总结、全文转载或 X 接入；技术关键词过滤不等于全文审核。

可选 `storage.news_dir` 默认 `uploads/news`，生产应设为与 release 分离的持久目录，如 `/var/lib/yia-blog/news`；不需要建表或修改 JWT。来源菜单适配深浅主题与短屏，支持触屏、方向键/Home/End/Enter/Escape、Tab 和外部关闭。

历史本机验收（2026-12-01）：预览地址曾为 `http://127.0.0.1:4190/news`，Go 全量 test/vet/Linux 构建、前端 237 项/类型/生产构建、最终相关 14 项及六组浏览器检查通过。284 条内容、155 条 AI 发现和 45 个项目是当时的本机快照，不是固定数量或当前线上统计。

上线验收（2026-12-02）：资讯版本已实际发布，公开页面与资源哈希、公网 API、项目/视频筛选及桌面/手机布局通过核验；当时线上快照为 275 条内容、155 条 AI 发现、45 个项目，18 来源中 17 个获取成功，未成功来源如实显示状态并按原更新机制重试。真机 Safari 和多实例采集仍未验收。当前入口为 [技术资讯](https://sryia.cn/news)，GitHub 示例 `?view=projects`，Seedance 示例 `?view=focus&category=video&family=bytedance`。
