import type { AILearningRecord } from '../api/ai'

/** 与服务端一致按 Unicode 字符验证，保留超长原文供用户编辑。 */
export function learningLengthError(record: Pick<AILearningRecord, 'question' | 'answer' | 'correction' | 'next_step'>): { field: string; limit: number } | null {
  const fields: readonly [string, string, number][] = [
    ['学习题目', record.question.trim(), 4000],
    ['我的回答', record.answer, 12000],
    ['纠错与薄弱点', record.correction, 8000],
    ['下一步与接续点', record.next_step, 2000],
  ]
  for (const [field, text, limit] of fields) if ([...text].length > limit) return { field, limit }
  return null
}
