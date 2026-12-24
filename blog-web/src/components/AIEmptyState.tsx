import { useI18n } from '../i18n'
import UiIcon from './UiIcon'

interface Props {
  privateKnowledge: boolean
  onPickPrompt: (question: string) => void
}

export default function AIEmptyState({ privateKnowledge, onPickPrompt }: Props) {
  const { t } = useI18n()
  const prompts = privateKnowledge ? [
    { icon: 'book', title: '练习面试', question: '按照资料里的学习进度，继续问我一道面试题。' },
    { icon: 'code', title: '理解项目', question: '结合我的项目，解释 JWT 为什么需要 token_version。' },
    { icon: 'activity', title: '排查问题', question: '帮我分析博客首次访问慢的原因，给出修改方案。' },
  ] as const : [
    { icon: 'book', title: '练习面试', question: '请问我一道 Go 后端面试题，等我回答后再点评。' },
    { icon: 'code', title: '理解代码', question: '解释 JWT 与 token_version 的用途，给出一个简单例子。' },
    { icon: 'activity', title: '排查问题', question: '我会提供遇到的问题，请帮我分析原因和排查步骤。' },
  ] as const

  return <div className="ai-empty">
    <div className="ai-empty-mark" aria-hidden="true">Y<span>.</span></div>
    <p className="eyebrow">YIA-BLOG / YOUR WORKSPACE</p>
    <h2>{t('今天想聊什么？')}</h2>
    <p>{t('练一道面试题，或把项目里的一个问题讲清楚。')}</p>
    <div className="ai-prompts">
      {prompts.map(prompt => <button type="button" key={prompt.title} onClick={() => onPickPrompt(t(prompt.question))}>
        <UiIcon name={prompt.icon} size={19} />
        <strong>{t(prompt.title)}</strong>
        <span>{t(prompt.question)}</span>
        <UiIcon name="arrow" size={15} />
      </button>)}
    </div>
  </div>
}
