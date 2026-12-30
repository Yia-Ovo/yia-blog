import { describe, expect, it } from 'vitest'
import { renderAIAnswer } from '../src/lib/aiAnswer'

describe('renderAIAnswer semantic hierarchy', () => {
  it('promotes standalone bold lines and leading bold lines to heading styling while keeping inline bold and choice labels distinct', () => {
    const source = [
      '**第 116 题｜单选（程序基础：Python 字典计数读码）**',
      '执行下面这段 Python 代码，终端最终输出的结果是哪一项？',
      '',
      'A. `3 2`',
      'B. `3 4`',
      '',
      '**第 117 题｜多选（大数据与数据挖掘进阶）**',
      '',
      '关于 Spark，下列说法**正确**的有哪些？包含**A**和**B**两处重点。',
    ].join('\n')

    const host = document.createElement('div')
    host.innerHTML = renderAIAnswer(source)

    const inlineLead = host.querySelector('strong.ai-lead-heading-inline')
    expect(inlineLead?.textContent).toBe('第 116 题｜单选（程序基础：Python 字典计数读码）')

    const blockLead = host.querySelector('p.ai-lead-heading')
    expect(blockLead?.textContent).toBe('第 117 题｜多选（大数据与数据挖掘进阶）')

    const optionLabels = Array.from(host.querySelectorAll('.ai-option-label')).map(el => el.textContent)
    expect(optionLabels).toEqual(['A.', 'B.'])

    // 行内加粗（正确 / A / B）保持普通 <strong>，不被误标为小标题
    const regularStrongs = Array.from(host.querySelectorAll('strong:not(.ai-lead-heading-inline)'))
      .filter(el => !el.closest('p.ai-lead-heading'))
      .map(el => el.textContent)
    expect(regularStrongs).toEqual(['正确', 'A', 'B'])
  })

  it('strips external images from AI answers', () => {
    const html = renderAIAnswer('说明 ![tracker](https://example.com/pixel.png)')
    expect(html).not.toContain('<img')
  })

  it('colors correct and incorrect verdicts without marking question prompts', () => {
    const source = [
      '关于数据安全，下列说法正确的有：',
      '',
      '- A. 正确：甲',
      '- B. 错误：乙',
      '',
      'C. 正确：丙',
      '',
      'D. 错误：丁',
      '',
      '**第 20 题｜正确答案 A｜你的选择 B**',
    ].join('\n')
    const host = document.createElement('div')
    host.innerHTML = renderAIAnswer(source)

    const prompt = host.querySelectorAll('p')[0]!
    expect(prompt.textContent).toContain('正确')
    expect(prompt.querySelector('.ai-verdict-correct')).toBeNull()

    const correct = host.querySelector<HTMLLIElement>('li[data-verdict="correct"]')!
    const incorrect = host.querySelector<HTMLLIElement>('li[data-verdict="incorrect"]')!
    expect(correct.querySelector('.ai-option-label')?.textContent).toBe('A.')
    expect(correct.querySelector('.ai-verdict-correct')?.textContent).toBe('正确')
    expect(incorrect.querySelector('.ai-option-label')?.textContent).toBe('B.')
    expect(incorrect.querySelector('.ai-verdict-wrong')?.textContent).toBe('错误')
    expect(host.querySelector('p[data-verdict="correct"] .ai-verdict-correct')?.textContent).toBe('正确')
    expect(host.querySelector('p[data-verdict="incorrect"] .ai-verdict-wrong')?.textContent).toBe('错误')
    expect(host.querySelector('p.ai-lead-heading .ai-verdict-correct')?.textContent).toBe('正确答案')
  })

  it('renders CJK bold spans adjacent to punctuation without touching code blocks or inline code', () => {
    const source = [
      '**重点方向是补AI应用能力。**纯算法、模型训练岗位目前与你已有经历距离较大。',
      '',
      '建议**（先做 `go test` 项目）**再投，保留 `**行内代码。**不改` 与 2**3 **重点。**继续。',
      '',
      '```md',
      '**代码块里的。**不要渲染',
      '```',
    ].join('\n')

    const host = document.createElement('div')
    host.innerHTML = renderAIAnswer(source)

    const strongs = Array.from(host.querySelectorAll('strong')).map(el => el.textContent)
    expect(strongs).toEqual([
      '重点方向是补AI应用能力。',
      '（先做 go test 项目）',
      '重点。',
    ])
    expect(host.querySelector('p')?.textContent).not.toContain('**')
    expect(host.querySelectorAll('p')[1]?.textContent).toContain('2**3 重点。继续。')
    expect(host.querySelector('pre code')?.textContent).toContain('**代码块里的。**不要渲染')
    const inlineCodes = Array.from(host.querySelectorAll(':not(pre) > code')).map(el => el.textContent)
    expect(inlineCodes).toEqual(['go test', '**行内代码。**不改'])
  })
})
