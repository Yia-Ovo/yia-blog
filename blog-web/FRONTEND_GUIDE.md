# Yia 前端规范（Evergreen 基线 V2.0）

适用范围：`blog-web/` 的页面、组件、样式、交互、多语言与前端验证。

本规范为**长期权威基线（Evergreen Baseline）**——所有已确认并上线的基线规则直接合并在正文章节中，不保留互相覆盖的过时条文。如需追溯早期逐日改造日记，详见本机私有归档 `.private/99-归档/FRONTEND_GUIDE-历史改造日志-20261223.md`；发布与线上性能门禁见 [deploy/RELEASE_GUIDE.md](../deploy/RELEASE_GUIDE.md)。

---

## 1. 使用与维护原则

1. 修改 `blog-web/` 前先读根目录 [CLAUDE.md](../CLAUDE.md)，再读本规范与目标模块源码，核对工作区未提交改动。
2. 用户本次明确需求优先于历史基线；无新设计指令时，完整保留已确认的布局、主题差异与移除项，不借局部修复重排全站。
3. **禁止在文首堆叠长篇日期日记**：新需求改变设计基线时，**直接更新对应正文章节**，并在文末「变更记录」追加一行摘要，始终保持单一无冲突规范。
4. 旧分支或 worktree 合并前逐项核对第 6 / 7 节的「禁止恢复项」，不得以“旧版有”为由恢复已移除入口。

---

## 2. 视觉与共用框架

整体采用 Journal / Studio 风格：衬线标题、清晰正文、细线图标（复用 `UiIcon`）、柔和面板、中性选中底色与适度留白。

| 要素 | 基线约束 |
| --- | --- |
| 页面宽度 | `.container` 桌面最大 `1200px`，默认总横向留白 `72px`；`≤1200px` 为 `48px`；`≤540px` 为 `32px` |
| 左侧导航 | 桌面宽 `228px`（固定视口高度、超长时仅内部滚动，短屏隐藏装饰卡保导航），`≤1200px` 为 `200px`；`≤760px` 常规页切顶部单行导航，手机 AI 使用第 6 节下拉控制面板 |
| 工作区标题与面板 | 复用 `.workspace-page` / `.workspace-heading` / `.workspace-panel`（`16px` 圆角、细边框、桌面内边距 `26px`） |
| 字体与图标 | 复用 `--serif` / `--sans` / `--mono`；纯图标按钮必须带可访问名称 |
| 主题变量 | 使用 `--bg` / `--bg-elevated` / `--surface` / `--surface-soft` / `--text` / `--muted` / `--accent` / `--border`；禁止写死纯黑/纯白绕开每日外观配色（封面反白文字与真实语义状态色除外） |
| 固定外壳页 | AI、登录/注册/管理员登录、用户与管理员个人资料页保留共用页头与页脚并在固定视口内滚动；退出后恢复普通整页滚动 |

---

## 3. 首页、主题切换与公开静态 CDN

- **首屏固定顺序**：刊头 → 主视觉 → 今日小记（天气、每日一言）→ 文章列表。禁止用浅色 `order` 把天气/一言移到文章之后；长内容或短视口允许自然增长，不固定高度裁切。
- **深浅主题封面差异**：
  - 浅色（开灯）：杂志式文字与独立封面双栏（小屏单列），保留独立图框、注脚、衬线与较方正按钮，正文由 `editorial.css` 管理。
  - 深色（关灯）：全幅背景图、遮罩与文字叠放，保留 Studio 圆角大图。
  - 切换主题不重置筛选、输入、登录状态或当前阅读位置；HTML 启动脚本在 CSS/模块前读取本地主题（仅 `light` 为浅色，其余深色）。
- **每日画作与公开 CDN**：
  - 默认封面初始不下载，已解码每日画作先写入内联外观再揭示，API/解码失败回退默认图。
  - `VITE_PUBLIC_CDN_ORIGIN` 默认关闭；启用后仅映射 catalog 内公开 appearance JPEG（5 秒子预算，失败回原站，与外观 hook 共用 20 秒父预算；取消不回源、迟到 Blob 释放）。API、鉴权与私有附件严禁走 CDN。

---

## 4. 滚动与阅读进度规范

| 滚动区域 | 规则 | 实现入口 |
| --- | --- | --- |
| 普通整页 & 固定外壳正文 | 顶部 `3px` 主题色横向阅读进度线；常规主题隐藏原生竖条，保留原生滚动与锚点 | `PageScrollProgress`、`style.css` |
| AI 消息区 | 窗口顶部 `2px` 进度线，隐藏原生竖条；加载旧消息保留阅读位置，保留「跳到最新」入口 | `AIView.tsx`、`ai.css` |
| 左侧菜单 & 看板公告 | 实际滚动时 `160ms` 淡入细滑块，停止约 `1200ms` 后 `420ms` 淡出；hover/focus 不常亮、显隐不引起内容横移 | `useScrollActivity`、`.scrollbar-on-scroll` |

- 禁止靠改 `overflow` 伪装隐藏滚动条或局部覆盖 `scrollbar-width: thin` 暴露系统灰条；回顶按钮维持 `44px` 并归还焦点；高对比模式保留系统滚动条；遵守 `prefers-reduced-motion`。

---

## 5. 菜单、筛选、无障碍与四语约定

- 语言菜单、模型菜单、来源菜单共用柔和圆角浮层与中性选中底色 + 勾选标记；均须支持方向键、Enter、Escape、Tab 与外部点击关闭及焦点恢复，浮层定位于可见视口不被卡片裁切。
- 资讯阅读模式条与管理文章状态筛选使用柔和分段样式（不覆盖导航 `active` 边框）。
- **触区与字号**：手机端（`≤760px`）输入字号保持 `16px`（防 iOS 自动放大），主要操作按钮/入口保持 `≥44px` 触区（模型/模式紧凑触发器可见 `32px` 时须保留 `44px` 可点击区）。
- **四语同步**：所有界面新增文案必须同步 `zh-CN` / `en` / `ja` / `vi` 并保持占位参数一致；页面专属词条随懒模块注册，公共壳词条随首屏加载。用户文章、评论和 AI 回复不作为词条翻译。

---

## 6. AI 助手工作台基线（已上线最新状态）

### 6.1 固定窗口与 CLI 记录流视觉
- 固定在 `.container` 与实际可见视口内（`useAIViewport` 跟踪 `VisualViewport` 高度与顶部偏移），保留共用页头与页脚；高度链 `workspace → main → page → panel → messages` 保持 `min-height: 0` / `min-width: 0`。
- **CLI 记录流风格**：顶栏细线底隔 + `※` 标题前缀 + 等宽胶囊；用户提问为全宽左对齐提示条（`>` 前缀与细左边框）；助手回复为 `●` 圆点 + `Y.` 徽章 + 纵向引导细线；状态/错误/参考资料用 `└` 树形连接符；输入框带 `>` 提示符（`aria-hidden`）。
- **答案语义排版与安全渲染**（[aiAnswer.ts](src/lib/aiAnswer.ts)、[aiMath.ts](src/lib/aiMath.ts)）：
  - LaTeX 公式（`$$...$$`、`$...$`、`\[...\]`、`\(...\)`）先经 `formatAIMathMarkdown` 转为可读排版（按命令边界查表、跳过代码块/行内代码/纯货币文本、行内公式转义 Markdown 修饰符防 `_` 变斜体），再走 `marked + DOMPurify` 并剥离外链 `<img>`。
  - 独立整行加粗标为小标题（`.ai-lead-heading` / `.ai-lead-heading-inline`）、行首选项 `A.`–`H.` 标为选项标签（`.ai-option-label`），默认行内加粗采用清透冰青重点色（深色关灯模式下给青色加粗、紫标题、蓝行内代码与流式光标叠加极克制低透明度微光，浅色与高对比度模式自动关闭光效），与 `yia-chat` 终端冰青语义色一致；顶栏提供「冰青 / 素雅」一键切换（本地持久化并同步至项目互通），切至素雅文档风时改为亮白/墨黑微底纹标注并完全关闭光效。

### 6.2 历史、模型、联网搜索与项目双端互通
- **统一历史列表**：桌面侧栏与手机抽屉共用单一按更新时间排序列表（以 Codex / 网页 / 项目互通标签区分），移除手动“同步本地历史”入口；归档记录自动隐藏，若当前会话被归档则停轮询、锁发送但保留草稿与请求编号。
- **新建与模式切换**：「新建对话」默认进入通用聊天；仅私有资料超管在底部输入栏左侧展示紧凑「项目资料」切换开关（Codex 原聊天不展示）。
- **模型选择**：支持默认通道 / Neon（`gemini`）/ CC（`cc`，显示实际模型 ID）；同网页会话切换模型保留历史与草稿；Codex 原聊天切网站模型时优先走服务端固定快照接续（含可编辑接续说明与原文分页弹窗），未确认发送或持有原文件草稿时禁止切换。
- **受控默认智能联网与端到端实时流式输出**：不再在输入框底部展示「联网」开关按钮/标签；服务端启用搜索仓储后，由后端 Domain 层按默认规则智能触发公开网页检索（通用模式默认联网，跳过极短口令/选项、含凭据或整段粘贴代码；项目资料模式仅对外部/时效问题触发），检索失败静默降级；参考资料区仍将 `http(s)://` 渲染为 `noopener noreferrer` 安全外链。网页对话发送后通过 `GET /admin/ai/events` 订阅 SSE 实时渲染模型增量吐字与自动切通道状态，SSE 不可用时自动平滑回退 2 秒轮询。
- **项目双端互通（`CC`/`Neon`/`Sol`）**：直接并入左侧统一历史列表与主聊天区；`Sol 接力`、`SessionLedger`、`关闭互通`、`重连实时流` 收纳于顶部折叠「会话控制」；远程审批卡内联展示（超时禁用、断流暂停）；`uncertain` 待核对告警卡**底部停靠在输入区正上方**（短屏内部滚动），核对仅解除门禁不重放。

### 6.3 附件、PDF、粘贴自动封装与桥接原文件
- **附件菜单**：独立浮层按可见视口定位，不撑高输入区；保留原图草稿点击预览弹窗（支持 Escape / 背景点击 / 焦点恢复 / 释放 Blob URL）。
- **粘贴超 4000 字自动封装**：输入框粘贴纯文本超过 4000 个 Unicode 字符时自动封装为 `.md` 或 `.txt` 附件并保留已有草稿（网页聊天单文件 8000 字 / 64 KB、合计 12000 字、最多 3 份；8001–12000 字按换行拆分；Codex 原聊天走 5 MB 原文件上传）。
- **PDF 客户端解析**：网页聊天本地提取正文转 `.txt` 附件（上限 5 MB / 20 页 / 8000 字，拒绝扫描件/加密/损坏 PDF，不上传原 PDF）。
- **桥接附件（Codex 原聊天）**：兼容手机文件名英文冒号转全角冒号与长名安全截断；大于 `300 KiB` 的图片弹窗优先加载 `1600px` 高清展示预览（`variant: "display"`，超时 `30s`），并保留按需「查看原图」（超时 `120s`）与「下载原文件」；网页端原文件下载走 `/admin/ai/bridge/attachment/download` 按 `256 KiB` 分片拉取、自动重试（含 429 退避）、校验字节长度与 SHA-256，卸载/切聊天时取消请求并立即释放全部 Blob URL。
- **电脑自动同步弹窗（`AIBridgePanel`）**：默认仅展示设备在线状态与待核对/已核对/近期已完成记录；安装说明、脚本命令、「生成配对码」「解除电脑配对」折叠进 `<details className="ai-bridge-setup">`（已配对默认收起、未配对默认展开）。

### 6.4 手机 AI 下拉控制面板
- 取消可见“菜单”按钮，顶部保留紧凑品牌与右上 `≥44px` 细握柄；支持右上向左下跟手拖出玻璃面板与上滑收起，保留键盘/读屏打开、原生模态、Escape/外部关闭与草稿保留。

### 6.5 AI 模块保留项与禁止恢复项

| 保留项 | 禁止擅自恢复项 |
| --- | --- |
| 合并历史单列表、底部「项目资料」开关、默认智能联网（无按钮）、模型菜单、附件浮层、原图预览/分片下载、专注阅读、项目双端互通、折叠配对面板、共用页脚 | 顶栏右上角 `.ai-tools` 六点下拉中的「代码任务」「模拟面试」入口、手动「同步本地历史」按钮、「长期记忆」按钮与弹窗、「保存当前结论」、顶部独立「通用聊天」说明条、「返回管理」按钮、底部「联网」开关按钮/标签 |

---

## 7. 资讯、数据看板与已移除模块

- **资讯页**：复用工作区外壳，保留精选发现、GitHub 发现、全部动态、分类/来源筛选、分页与原文链接。
- **数据看板**：复用 `.workspace-panel` 外壳（不加全宽覆盖）；宽屏 `2:1:1` 三栏，`≤1000px` 公告整行 + 双卡并列，`≤700px` 单列。
  - **「服务可用性」卡片**（[HomeUpdates.tsx](src/components/HomeUpdates.tsx)）：已接入真实 `GET /api/blog/v1/traffic/summary`（10 秒轮询，页面隐藏自动暂停）；无样本时如实展示 `idle`（`运行中 · 暂无近期流量`，**绝不伪造 100%**），接口异常显示错误与重试。
  - **「实时并发与流量监测」面板**（[TrafficMonitorPanel.tsx](src/components/TrafficMonitorPanel.tsx)）：仅管理员登录时在看板下方展示，请求 `GET /api/blog/v1/admin/traffic/metrics`（3 秒轮询，支持暂停/恢复且暂停不多发请求、切后台自动暂停、切换账号取消请求），展示 RPS、在途/峰值并发、P50/P95/P99、4xx/5xx/429、Go 运行时、60 秒 SVG 趋势与 Top 归一化路由。
- **已移除模块**：独立「学习资料」模块已移除，不得恢复导航、路由或接口调用（不删真实私有文件）。

---

## 8. 管理员账号与统一角色基线

- 实际入口为 `/admin/admins`（管理员管理）与 `/admin/users`（用户管理）；授权完全依据服务端 `permissions` / `article_scope` / `is_owner`，未知或旧缓存拒绝授权，前端提示不能替代后端领域规则。
- **统一角色**：仅 `0` 超级管理员（唯一系统所有者，可治理账号）与 `1` 普通管理员（可管理全部文章、评论、分类与普通用户）；不提供角色 2/3 选择或调整角色表单；用户状态为 `1 启用 / 2 禁用 / 3 锁定`，管理员状态为 `1 启用 / 0 禁用`。
- **界面基线**：管理员页列表为主（PC 细线表格、`≤760px` 逐账号卡片），点「新建管理员」打开轻量原生弹窗（最大宽 `420px`、手机两侧留白 `≥32px`、名称/密码可见高度 `36px` 配合 `<label>` 提供 `≥44px` 点击区、按钮 `≥44px`）；提交中禁重复点击，失败留草稿，权限撤销或切身份立即关闭弹窗并清除密码、丢弃迟到响应。

---

## 9. 状态、安全与修改验收流程

- **工程约定**：TypeScript 严禁随意 `any`；异步请求支持 `AbortSignal`，迟到响应不覆盖新身份/新路由/草稿；通过 `src/api/http.ts` 检查 HTTP 状态（含 429）与业务 `code`；密码不进持久存储/日志/URL，密钥严禁进 `VITE_*`。
- **最小验证清单**：
  1. 修改后在 `blog-web/` 执行 `npm test`（或 `npm.cmd test`）与 `npm run build`（含 `tsc --noEmit`）；涉及真实交互（取消、焦点、滚动、权限撤销）补行为单测，不写复述 CSS 的空测试。
  2. 核对桌面（`1366×768` / `1920×1080`）与手机（`320px` / `390px`）深浅主题、短视口/键盘与四语长文案；工具不可用时如实区分“单测/构建通过”“入口可达”“真机确认”。
  3. 若新增首页公开 API，同步更新 [deploy/check_release_live.mjs](../deploy/check_release_live.mjs) 与 [test_release_live.mjs](../deploy/test_release_live.mjs)。

---

## 10. 核心实现入口与变更记录

| 模块 | 参考文件 |
| --- | --- |
| 共用框架、主题与滚动 | [App.tsx](src/App.tsx)、[style.css](src/style.css)、[PageScrollProgress.tsx](src/components/PageScrollProgress.tsx)、[useScrollActivity.ts](src/hooks/useScrollActivity.ts) |
| 首页、天气、一言与画作 CDN | [HomeView.tsx](src/views/HomeView.tsx)、[home-layout.css](src/views/home-layout.css)、[editorial.css](src/views/editorial.css)、[WeatherCard.tsx](src/components/WeatherCard.tsx)、[DailyQuoteCard.tsx](src/components/DailyQuoteCard.tsx) |
| AI 工作台、排版与附件 | [AIView.tsx](src/views/AIView.tsx)、[ai.css](src/views/ai.css)、[AIChatNavigator.tsx](src/components/AIChatNavigator.tsx)、[aiOutline.ts](src/lib/aiOutline.ts)、[AIBridgePanel.tsx](src/components/AIBridgePanel.tsx)、[AIProjectLinkPanel.tsx](src/components/AIProjectLinkPanel.tsx)、[aiAnswer.ts](src/lib/aiAnswer.ts)、[aiMath.ts](src/lib/aiMath.ts)、[AIBridgeMessageAttachments.tsx](src/components/AIBridgeMessageAttachments.tsx) |
| 手机下拉面板与视口 | [AIMobileMenu.tsx](src/components/AIMobileMenu.tsx)、[useAIViewport.ts](src/hooks/useAIViewport.ts) |
| 资讯、看板与流量监控 | [NewsView.tsx](src/views/NewsView.tsx)、[DashboardView.tsx](src/views/DashboardView.tsx)、[HomeUpdates.tsx](src/components/HomeUpdates.tsx)、[TrafficMonitorPanel.tsx](src/components/TrafficMonitorPanel.tsx) |
| 账号、权限与 HTTP 客户端 | [AccountsView.tsx](src/views/AccountsView.tsx)、[AuthView.tsx](src/views/AuthView.tsx)、[http.ts](src/api/http.ts)、[session.ts](src/stores/session.ts) |

| 版本 | 日期 | 摘要 |
| --- | --- | --- |
| V1.0–V1.5 | 2026-12-05 ~ 12-10 | 确立 Journal/Studio 深浅基线、空闲滚动条、AI/登录固定外壳、手机下拉控制面板、首屏优化与公开静态 CDN 上线 |
| V1.6–V1.9 | 2026-12-12 ~ 12-17 | 独立 CC/Neon 模型标识、统一角色（超管+普通管理员）与 420px 轻量创建弹窗、历史单列表合并、PDF 文本转换与固定快照接续 |
| V2.0 | 2026-12-23 | 收口为无冲突 Evergreen 基线（原逐日日志归档 `.private/99-归档/`）；纳入项目双端互通、CLI 记录流与 `aiAnswer`/`aiMath` 渲染、联网搜索、粘贴封装与分片下载、顶部菜单/配对弹窗精简、以及数据看板实时并发与流量监测 |
| V2.1 | 2026-12-24 | 移除 AI 输入栏底部「联网」按钮/标签，改为服务端默认智能联网；网页 AI 接入端到端 SSE 平滑流式吐字与自动通道兜底、切会话缓存防欢迎页闪烁，并将 AI/CLI 行内加粗升级为清透冰青（深色含极微柔光） |
| V2.2 | 2026-12-25 | 全站补齐 A1–A5（网页/Codex/项目互通/快照切换防闪烁与按 token 隔离缓存）及 B1–B4（资讯/首页/后台列表同身份平滑过渡）；AI 聊天与项目互通统一升级为「策略 Y 新提问吸顶自然生长 + 底部居中单枚回底圆钮 + 滑动渐显两级对话目录（桌面右侧极简刻度导轨 / 手机全视口 Portal 底部抽屉）+ 回答底部复制与网页安全重试」 |
