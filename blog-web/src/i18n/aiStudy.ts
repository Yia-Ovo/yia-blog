import { registerMessages } from './index'

registerMessages('ai-study', {
  '云端训练': { en: 'Cloud study', ja: 'クラウド学習', vi: 'Học trên đám mây' },
  '云端继续刷题': { en: 'Continue study in cloud', ja: 'クラウドで演習を続ける', vi: 'Tiếp tục luyện tập trên đám mây' },
  '训练状态读取失败': { en: 'Could not read study status', ja: '学習状態を取得できませんでした', vi: 'Không đọc được trạng thái học tập' },
  '正在读取训练记忆…': { en: 'Reading study memory…', ja: '学習メモリーを読み込み中…', vi: 'Đang đọc bộ nhớ học tập…' },
  '云端记忆已就绪': { en: 'Cloud memory ready', ja: 'クラウドメモリー準備完了', vi: 'Bộ nhớ đám mây đã sẵn sàng' },
  '尚无已保存训练': { en: 'No saved study yet', ja: '保存済みの学習はまだありません', vi: 'Chưa có học tập được lưu' },
  '草稿未发送': { en: 'Draft unsent', ja: '下書き未送信', vi: 'Bản nháp chưa gửi' },
  '同项目同主题的所有模型共用训练记忆，电脑关机后也可继续。': { en: 'All models share study memory for this project and topic. Continue when your computer is off.', ja: '同じプロジェクトとテーマでは全モデルが学習メモリーを共有し、パソコンの電源が切れていても続行できます。', vi: 'Mọi mô hình dùng chung bộ nhớ học tập của dự án và chủ đề này. Bạn có thể tiếp tục khi máy tính tắt.' },
  '来源项目': { en: 'Source project', ja: '元のプロジェクト', vi: 'Dự án nguồn' },
  '最近同步：{time} · 版本 {revision}': { en: 'Last synced: {time} · Revision {revision}', ja: '最終同期：{time} · バージョン {revision}', vi: 'Đồng bộ gần nhất: {time} · Phiên bản {revision}' },
  '仅使用已同步到服务器的资料；电脑未上传的私有文件暂不可用。': { en: 'Only sources synced to the server are available. Private files not uploaded from your computer are unavailable.', ja: 'サーバーに同期済みの資料のみ使用します。パソコンから未アップロードの非公開ファイルは利用できません。', vi: 'Chỉ dùng tài liệu đã đồng bộ lên máy chủ. Tệp riêng chưa tải từ máy tính lên chưa khả dụng.' },
  '下一题': { en: 'Next question', ja: '次の問題', vi: 'Câu hỏi tiếp theo' },
  '单独发送“长期记忆化”保存当前训练，成功后显示服务器回执。': { en: 'Send “长期记忆化” by itself to save this study. A server receipt confirms success.', ja: '「长期记忆化」だけを送信すると学習を保存します。成功時はサーバーの確認が表示されます。', vi: 'Gửi riêng “长期记忆化” để lưu học tập. Biên nhận máy chủ xác nhận thành công.' },
  '当前草稿尚未发送，未计入云端记忆。': { en: 'This draft is unsent and has not been added to cloud memory.', ja: 'この下書きは未送信のためクラウドメモリーに含まれていません。', vi: 'Bản nháp chưa gửi và chưa được đưa vào bộ nhớ đám mây.' },
  '刷新训练状态': { en: 'Refresh study status', ja: '学習状態を更新', vi: 'Làm mới trạng thái học tập' },
  '电脑当前离线，可在云端继续同项目训练。': { en: 'Your computer is offline. Continue this project’s study in the cloud.', ja: 'パソコンはオフラインです。同じプロジェクトの学習をクラウドで続行できます。', vi: 'Máy tính đang ngoại tuyến. Tiếp tục học dự án này trên đám mây.' },
  '电脑离线，输入已保留；请使用“云端继续刷题”。': { en: 'Your computer is offline. Your draft is kept. Use “Continue study in cloud”.', ja: 'パソコンはオフラインです。入力を保持しました。「クラウドで演習を続ける」を使用してください。', vi: 'Máy tính ngoại tuyến. Bản nháp đã được giữ. Hãy dùng “Tiếp tục luyện tập trên đám mây”.' },
  '请先重试或核对原输入，再切换云端训练。': { en: 'Retry or review the original input before switching to cloud study.', ja: '元の入力を再試行または確認してからクラウド学習に切り替えてください。', vi: 'Thử lại hoặc kiểm tra nội dung gốc trước khi chuyển sang học trên đám mây.' },
  '已转到云端训练；请发送“长期记忆化”完成保存。': { en: 'Cloud study is open. Send “长期记忆化” to complete the save.', ja: 'クラウド学習に移りました。「长期记忆化」を送信して保存を完了してください。', vi: 'Đã mở học trên đám mây. Gửi “长期记忆化” để hoàn tất lưu.' },
})
