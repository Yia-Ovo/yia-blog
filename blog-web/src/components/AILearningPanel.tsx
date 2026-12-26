import '../i18n/aiWorkspace'
import { useEffect, useRef, useState } from 'react'
import { aiApi, type AILearningRecord, type AIMessage } from '../api/ai'
import { errorMessage } from '../api/http'
import { useI18n } from '../i18n'
import { learningLengthError } from '../lib/aiLearning'

type Draft = Omit<AILearningRecord, 'updated_at'> & { scoreText: string }
const emptyDraft = (conversationId: string): Draft => ({ id: crypto.randomUUID(), conversation_id: conversationId, question: '', answer: '', correction: '', next_step: '', review_at: '', scoreText: '' })

export default function AILearningPanel({ conversationId, messages }: { conversationId: string; messages: AIMessage[] }) {
  const { t } = useI18n()
  const [records, setRecords] = useState<AILearningRecord[]>([])
  const [draft, setDraft] = useState(() => emptyDraft(conversationId))
  const [busy, setBusy] = useState(false)
  const [loading, setLoading] = useState(true)
  const mutating = useRef(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const active = useRef<AbortController | null>(null)
  useEffect(() => {
    active.current?.abort()
    mutating.current = false
    setBusy(false); setLoading(true); setRecords([]); setNotice('')
    const controller = new AbortController()
    active.current = controller
    setDraft(emptyDraft(conversationId))
    setError('')
    void aiApi.learning(conversationId || undefined, controller.signal).then(value => {
      if (!controller.signal.aborted) setRecords(value.records || [])
    }).catch(cause => { if (!controller.signal.aborted) setError(errorMessage(cause)) }).finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => { controller.abort(); active.current?.abort() }
  }, [conversationId])
  useEffect(() => () => { active.current?.abort() }, [])

  function useLatestAnswer() {
    let answerIndex = -1
    for (let index = messages.length - 1; index >= 0; index -= 1) {
      if (messages[index]?.role === 'assistant' && messages[index]?.status === 'completed') { answerIndex = index; break }
    }
    const answer = messages[answerIndex]
    const question = messages.slice(0, answerIndex).reverse().find(message => message.role === 'user')
    if (!question || !answer) { setError(t('当前会话暂无完整问答。')); return }
    const next = { ...emptyDraft(conversationId), question: question.content, answer: answer.content }
    setDraft(next)
    setNotice('')
    const lengthError = learningLengthError(next)
    setError(lengthError ? t('{field}最多 {limit} 字，请编辑后保存。', { field: t(lengthError.field), limit: lengthError.limit }) : '')
  }
  async function save() {
    if (busy || loading || mutating.current || !draft.question.trim()) return
    const lengthError = learningLengthError(draft)
    if (lengthError) { setError(t('{field}最多 {limit} 字，请编辑后保存。', { field: t(lengthError.field), limit: lengthError.limit })); return }
    const score = draft.scoreText === '' ? undefined : Number(draft.scoreText)
    if (score !== undefined && (!Number.isInteger(score) || score < 0 || score > 100)) { setError(t('评分须为 0 到 100 的整数。')); return }
    let reviewAt = ''
    if (draft.review_at) {
      const date = new Date(draft.review_at)
      if (!Number.isFinite(date.getTime())) { setError(t('请填写有效的复测时间。')); return }
      reviewAt = date.toISOString()
    }
    mutating.current = true
    active.current?.abort()
    setBusy(true); setError(''); setNotice('')
    const controller = new AbortController(); active.current = controller
    try {
      const saved = await aiApi.saveLearning({ id: draft.id, conversation_id: draft.conversation_id, question: draft.question.trim(), answer: draft.answer, correction: draft.correction, next_step: draft.next_step, score, review_at: reviewAt || undefined }, controller.signal)
      if (controller.signal.aborted) return
      setRecords(current => [saved, ...current.filter(item => item.id !== saved.id)])
      setDraft(emptyDraft(conversationId))
      setNotice(t('学习记录已保存。'))
    } catch (cause) { if (!controller.signal.aborted) setError(errorMessage(cause)) }
    finally { if (active.current === controller) { mutating.current = false; if (!controller.signal.aborted) setBusy(false) } }
  }
  async function remove(id: string) {
    if (busy || loading || mutating.current || !window.confirm(t('删除这条学习记录？'))) return
    mutating.current = true
    active.current?.abort()
    setBusy(true); setError('')
    const controller = new AbortController(); active.current = controller
    try {
      await aiApi.deleteLearning(id, controller.signal)
      if (!controller.signal.aborted) setRecords(current => current.filter(item => item.id !== id))
    } catch (cause) { if (!controller.signal.aborted) setError(errorMessage(cause)) }
    finally { if (active.current === controller) { mutating.current = false; if (!controller.signal.aborted) setBusy(false) } }
  }
  return <section className="ai-learning-panel" aria-labelledby="ai-learning-title">
    <h3 id="ai-learning-title">{t('学习记录与复测')}</h3>
    <p className="small-help">{t('确认题目、回答和纠错后保存；评分由你维护。')}</p>
    {loading && <p role="status">{t('正在加载…')}</p>}
    <button type="button" className="ai-tool-button" disabled={busy || loading} onClick={useLatestAnswer}>{t('采用当前最新问答')}</button>
    <fieldset disabled={busy || loading}>
      <label htmlFor="ai-learning-question">{t('学习题目')}</label><textarea id="ai-learning-question" rows={2} maxLength={8000} aria-describedby="ai-learning-question-count" value={draft.question} onChange={event => setDraft(current => ({ ...current, question: event.target.value }))} />
      <small id="ai-learning-question-count">{[...draft.question].length} / 4000</small>
      <label htmlFor="ai-learning-answer">{t('我的回答')}</label><textarea id="ai-learning-answer" rows={3} maxLength={24000} aria-describedby="ai-learning-answer-count" value={draft.answer} onChange={event => setDraft(current => ({ ...current, answer: event.target.value }))} />
      <small id="ai-learning-answer-count">{[...draft.answer].length} / 12000</small>
      <label htmlFor="ai-learning-correction">{t('纠错与薄弱点')}</label><textarea id="ai-learning-correction" rows={2} maxLength={16000} aria-describedby="ai-learning-correction-count" value={draft.correction} onChange={event => setDraft(current => ({ ...current, correction: event.target.value }))} />
      <small id="ai-learning-correction-count">{[...draft.correction].length} / 8000</small>
      <label htmlFor="ai-learning-score">{t('评分（可选）')}</label><input id="ai-learning-score" type="number" min="0" max="100" step="1" value={draft.scoreText} onChange={event => setDraft(current => ({ ...current, scoreText: event.target.value }))} />
      <label htmlFor="ai-learning-next">{t('下一步与接续点')}</label><textarea id="ai-learning-next" rows={2} maxLength={4000} aria-describedby="ai-learning-next-count" value={draft.next_step} onChange={event => setDraft(current => ({ ...current, next_step: event.target.value }))} />
      <small id="ai-learning-next-count">{[...draft.next_step].length} / 2000</small>
      <label htmlFor="ai-learning-review">{t('复测时间（可选）')}</label><input id="ai-learning-review" type="datetime-local" value={draft.review_at} onChange={event => setDraft(current => ({ ...current, review_at: event.target.value }))} />
      <button type="button" className="button" disabled={!draft.question.trim()} onClick={() => { void save() }}>{t(busy ? '正在保存…' : '保存学习记录')}</button>
    </fieldset>
    {error && <p className="form-error" role="alert">{error}</p>}{notice && <p role="status">{notice}</p>}
    <ul className="ai-learning-records">{records.map(item => <li key={item.id}>
      <strong>{item.question}</strong><p>{item.answer}</p>{item.correction && <p>{t('纠错与薄弱点')}：{item.correction}</p>}
      {item.score !== undefined && <small>{t('评分：{score}', { score: item.score })}</small>}
      {item.next_step && <p>{t('下一步与接续点')}：{item.next_step}</p>}
      {item.review_at && <small>{t('复测时间（可选）')}：{new Date(item.review_at).toLocaleString()}</small>}
      {item.updated_at && <small>{t('记录更新于')} <time dateTime={item.updated_at}>{new Date(item.updated_at).toLocaleString()}</time></small>}
      <div><button type="button" className="ai-tool-button" disabled={busy} onClick={() => { setDraft({ ...emptyDraft(conversationId), ...item, review_at: item.review_at ? new Date(new Date(item.review_at).getTime() - new Date(item.review_at).getTimezoneOffset() * 60000).toISOString().slice(0, 16) : '', scoreText: item.score === undefined ? '' : String(item.score) }); setNotice('') }}>{t('编辑学习记录')}</button>
      <button type="button" className="ai-tool-button" disabled={busy} onClick={() => { void remove(item.id) }}>{t('删除学习记录')}</button></div>
    </li>)}</ul>
  </section>
}
