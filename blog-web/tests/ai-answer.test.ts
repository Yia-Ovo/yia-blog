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
})
