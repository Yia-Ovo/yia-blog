import { registerMessages } from './index'

export const novelMessages = {
  '拖动阅读菜单': { en: 'Move reading menu', ja: '読書メニューを移動', vi: 'Di chuyển menu đọc' },
  '拖动调整位置，也可用方向键移动，Home 键复位': { en: 'Drag to move, or use arrow keys; Home resets position', ja: 'ドラッグまたは矢印キーで移動、Home キーで位置を戻す', vi: 'Kéo hoặc dùng phím mũi tên để di chuyển; Home để đặt lại' },
  "阅读菜单": {
    "en": "Reading menu",
    "ja": "読書メニュー",
    "vi": "Menu đọc"
  },
  "上一章": {
    "en": "Previous",
    "ja": "前の章",
    "vi": "Chương trước"
  },
  "下一章": {
    "en": "Next",
    "ja": "次の章",
    "vi": "Chương sau"
  },
  "目录": {
    "en": "Chapters",
    "ja": "目次",
    "vi": "Mục lục"
  },
  "回顶部": {
    "en": "Top",
    "ja": "先頭へ",
    "vi": "Lên đầu"
  },
  "关闭目录": {
    "en": "Close chapters",
    "ja": "目次を閉じる",
    "vi": "Đóng mục lục"
  },
  "正在加载章节…": {
    "en": "Loading chapters…",
    "ja": "章を読み込み中…",
    "vi": "Đang tải chương…"
  },
  "重新加载目录": {
    "en": "Retry chapters",
    "ja": "目次を再読み込み",
    "vi": "Tải lại mục lục"
  },
  "前往作品页": {
    "en": "About this novel",
    "ja": "作品ページへ",
    "vi": "Trang tác phẩm"
  },
  "没有可用的上一章": {
    "en": "No previous chapter available",
    "ja": "前の章はありません",
    "vi": "Không có chương trước"
  },
  "没有可用的下一章": {
    "en": "No next chapter available",
    "ja": "次の章はありません",
    "vi": "Không có chương sau"
  }
,
  "小说": {
    "en": "Fiction",
    "ja": "小説",
    "vi": "Tiểu thuyết"
  },
  "走进另一个世界": {
    "en": "Enter another world",
    "ja": "もうひとつの世界へ",
    "vi": "Bước vào thế giới khác"
  },
  "原创连载": {
    "en": "Original serial",
    "ja": "オリジナル連載",
    "vi": "Truyện gốc nhiều kỳ"
  },
  "第一部 · 连载中": {
    "en": "Volume One · Ongoing",
    "ja": "第一部 · 連載中",
    "vi": "Phần một · Đang ra chương"
  },
  "已公开 {count} 章": {
    "en": "{count} chapters available",
    "ja": "公開中：{count}章",
    "vi": "Đã đăng {count} chương"
  },
  "继续阅读": {
    "en": "Continue reading",
    "ja": "続きを読む",
    "vi": "Đọc tiếp"
  },
  "从头开始": {
    "en": "Start from the beginning",
    "ja": "最初から読む",
    "vi": "Đọc từ đầu"
  },
  "上次打开：{title}": {
    "en": "Last opened: {title}",
    "ja": "前回開いた章：{title}",
    "vi": "Đã mở gần nhất: {title}"
  },
  "阅读记录仅保存在当前浏览器，记录上次打开的章节。": {
    "en": "Your last opened chapter is saved only in this browser.",
    "ja": "前回開いた章を、このブラウザーにのみ保存します。",
    "vi": "Chương mở gần nhất chỉ được lưu trong trình duyệt này."
  },
  "章节目录": {
    "en": "Chapter list",
    "ja": "目次",
    "vi": "Mục lục"
  },
  "暂时没有可阅读的章节": {
    "en": "No chapters are available yet",
    "ja": "現在、読める章はありません",
    "vi": "Chưa có chương nào để đọc"
  },
  "上次阅读": {
    "en": "Last opened",
    "ja": "前回の章",
    "vi": "Đã mở gần nhất"
  },
  "返回章节目录": {
    "en": "Back to chapters",
    "ja": "目次に戻る",
    "vi": "Về mục lục"
  },
  "章节目录暂时无法加载，请稍后重试。": {
    "en": "The chapter list could not be loaded. Please try again.",
    "ja": "目次を読み込めませんでした。もう一度お試しください。",
    "vi": "Không thể tải mục lục. Vui lòng thử lại."
  },
  "门外不是熟悉的楼道，而是一座即将崩塌的未来。有人被征召而来，有人从未离开。回家的路，从这里开始。": {
    "en": "Beyond the door lies a future on the brink of collapse. Some are summoned here; others have never left. The journey home begins here.",
    "ja": "扉の向こうは見慣れた廊下ではなく、崩壊寸前の未来だった。召集された者も、そこを離れたことのない者もいる。帰り道は、ここから始まる。",
    "vi": "Bên ngoài cánh cửa là một tương lai bên bờ sụp đổ. Có người được triệu tập đến, có người chưa từng rời đi. Hành trình về nhà bắt đầu từ đây."
  }
} satisfies Record<string, { en: string; ja: string; vi: string }>

registerMessages('novel', novelMessages)
