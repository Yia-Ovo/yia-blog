import '../i18n/aiWorkspace'
import '../i18n/aiStudy'
import type { AIMessage } from '../api/ai'
import useAIStudySnapshot from '../hooks/useAIStudySnapshot'
import { useI18n } from '../i18n'

interface Props { messages: AIMessage[]; originLinkId?: string; studyId?: string; adminToken?: string }

/** 从已完成历史提取只读问答，不改原消息、不推测评分和摘要。 */
function completedPairs(messages: AIMessage[]) {
  const pairs: { question: string; answer: string; id: string }[] = []
  let question: AIMessage | undefined
  for (const message of messages) {
    if (message.role === 'user') question = message.status === 'completed' ? message : undefined
    else if (message.role === 'assistant' && message.status === 'completed' && message.content.trim() && question) {
      if (question.client_request_id && message.client_request_id && question.client_request_id !== message.client_request_id) continue
      const content = question.content.trim() ? question.content : question.attachments?.map(item => item.name).join('、') || ''
      if (content) pairs.push({ question: content, answer: message.content, id: message.id })
      question = undefined
    }
  }
  return pairs.slice(-3).reverse()
}

/** 自动训练记忆只读入口；保存事实由服务器版本确认，打开窗口不发写请求。 */
export default function AIResourceMemoryPanel({ messages, originLinkId = '', studyId = '', adminToken = '' }: Props) {
  const { t } = useI18n()
  const { snapshot, loading, error, refresh } = useAIStudySnapshot(originLinkId, studyId, adminToken)
  const bound = Boolean(originLinkId && studyId && adminToken)
  const ready = Boolean(snapshot && snapshot.revision > 0)
  const pairs = ready && snapshot ? [...snapshot.recent_turns].reverse().map(turn => ({ id: turn.request_id, question: turn.question, answer: turn.answer })) : completedPairs(messages)
  return <section className="ai-resource-auto-memory" aria-labelledby="ai-auto-memory-title">
    <h3 id="ai-auto-memory-title">{t('自动训练记忆')}</h3>
    <p className="small-help">{t('无需填写记忆；已关联训练的问答原文自动保存，失败会提示并保留原回答。')}</p>
    <p role="status">{t(!bound ? '当前会话尚未关联共享训练记忆' : loading ? '正在读取自动记忆…' : error ? '自动记忆保存状态暂不可确认' : ready ? '服务器已确认保存训练记忆' : '完成训练问答后自动建立记忆')}</p>
    {!bound && <p className="small-help">{t('从项目互通进入云端训练后，电脑与手机共用同一主题记忆。')}</p>}
    {ready && snapshot && <>
      <p>{t('最近同步：{time} · 版本 {revision}', { time: snapshot.updated_at, revision: snapshot.revision })}</p>
      {!snapshot.recent_turns.length && snapshot.pending_question && !snapshot.pending_question.startsWith('【最近已完成问答接续参考') && <details><summary>{t('已同步待答内容')}</summary><p>{snapshot.pending_question}</p></details>}
    </>}
    {error && <p className="form-error" role="alert">{error}</p>}
    {bound && <button type="button" className="ai-tool-button" disabled={loading} onClick={refresh}>{t('刷新训练状态')}</button>}
    <h4>{t(ready ? '服务器保存的问答原文' : '当前会话问答原文')}</h4>
    <p className="small-help">{t('以下仅展示已完成回复；待发送草稿和未完成回答不计入。')}</p>
    {pairs.length ? pairs.map((pair, index) => <details key={pair.id}>
      <summary>{t('最近第 {number} 组问答原文', { number: index + 1 })}</summary>
      <p>{pair.question}</p><p>{pair.answer}</p>
    </details>) : <p className="small-help">{t('当前会话暂无完整问答。')}</p>}
  </section>
}
