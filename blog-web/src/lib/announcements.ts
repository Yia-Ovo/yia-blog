export type AnnouncementStatus = 'default' | 'progress' | 'success' | 'warning' | 'error'

// 公告内容集中维护；完成状态由维护者确认，不根据日期自动判定。
export const announcementOverview = {
  date: '2026-11-27',
  title: '手机聊天阅读体验更新',
  description: '完成的同步记录已默认收起，聊天区更清爽。点击 AI 助手顶部的“电脑在线 / 电脑离线”可查看最近同步记录。',
  status: 'success' as AnnouncementStatus,
}

export const announcements: { date: string; title: string; description: string; status: AnnouncementStatus; href?: string }[] = [
  { date: '2026-11-27', title: '原聊天同步提示收起', description: '“已同步原会话”完成回执已移到顶部电脑状态里的“最近同步记录”，默认收起；真实问答以及等待、处理中、失败提示仍在聊天区显示。', status: 'success' },
  { date: '2026-11-15', title: '阅读链接无障碍优化', description: '“阅读全文”已补充对应文章标题，屏幕阅读器可以区分每篇文章的链接。支持中英日越四种界面语言。', status: 'success', href: 'https://github.com/Yia-Ovo/yia-blog/issues/1' },
  { date: '2026-11-06', title: '草稿恢复提醒获肯定', description: '收到对草稿恢复差异提醒的正面反馈。后续改动会保留这项保护，感谢认真体验与建议。', status: 'success' },
  { date: '2026-11-06', title: '首次访问体验优化', description: '精简首页加载资源，减少首次访问的下载量与等待。', status: 'success' },
  { date: '2026-11-02', title: '第一版正式上线', description: 'Yia Blog 第一版已上线，开启新的记录。', status: 'success' },
  { date: '2026-11-02', title: 'GitHub 仓库公开', description: '正在整理项目源码与 README，准备公开仓库并分享开发过程。', status: 'progress' },
  { date: '2026-11-02', title: 'Instagram · X 宣传', description: '正在准备 Instagram、X 的上线消息与项目介绍。', status: 'progress' },
]
