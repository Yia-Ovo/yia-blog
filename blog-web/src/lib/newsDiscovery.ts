import type { NewsItem } from '../api/news'
import type { Locale } from '../i18n'

interface ReadingNote { title: string; summary: string; why: string }
// 中文选读依据已核实的官方标题和公开视频说明；未匹配的动态保留原题与原摘要。
const notes: Record<string, ReadingNote> = {
  'FLUX 3 Image Klein': { title: 'FLUX 3 Image Klein：图像生成与编辑模型', summary: 'Black Forest Labs 官方介绍了面向图像生成、多参考图和图像编辑的模型。完整功能与开放方式可查看原文。', why: '准备使用图像生成或编辑模型时，可以从官方说明了解入口。' },
  'FLUX Video Upscale: 2K and 4K': { title: 'FLUX 视频放大：2K 与 4K 官方更新', summary: '这条官方动态聚焦视频放大及 2K、4K 输出。具体使用方式请查看原文。', why: '做视频创作时，可以关注输出规格和处理流程。' },
  'FLUX 3 Video, Part 1: Generation': { title: 'FLUX 3 Video：视频生成官方介绍', summary: 'Black Forest Labs 发布了视频生成方向的官方介绍。可以从产品定位与使用入口开始阅读。', why: '视频模型选择可以结合不同厂商的一手介绍。' },
  'Introducing Gemini 4 Neon': { title: 'Gemini 4 Neon 来了，重点是长任务与复杂编码', summary: 'Google 官方介绍：提供 100 万 token 上下文，面向复杂编码、知识工作和科学工作流，强调更快的端到端任务交付。', why: '想拿 AI 做项目，可以重点看任务完成、可控性和模型入口。' },
  'Introducing Gemini 4 Hydrogen': { title: 'Gemini 4 Hydrogen 发布：看官方模型新动向', summary: '官方发布了 Hydrogen 的介绍。准备选模型时，可以重点关注它的定位、开放方式与适用场景。', why: '从一手发布介绍了解模型选择。' },
  'Gemini 4 Carbon is now available': { title: 'Gemini 4 Carbon 现已可用', summary: '这条官方更新介绍 Carbon 的可用情况。阅读时可以关注模型入口和使用说明。', why: '把模型名称和实际使用方式联系起来。' },
  'Genie 4 is now available': { title: 'Genie 4 现已可用，先看官方介绍', summary: '官方发布了 Genie 4 的可用情况。可以从开放方式和产品定位开始了解。', why: '想尝试新模型，先核对可用入口与范围。' },
  'Gemini 4 Neon in Google Antigravity': { title: 'Gemini 4 Neon 已接入 Antigravity', summary: 'Antigravity 官方发布了 Neon 的接入介绍。想在 AI 开发环境里试这个模型，可以从这条更新开始。', why: '把“出了新模型”接到“在哪里试、怎么用”。' },
  'Bringing MCP Apps to Antigravity': { title: 'MCP Apps 来到 Antigravity，开发流程能怎么玩？', summary: '这条官方更新聚焦 MCP Apps 的接入。适合想扩展 AI 编辑器工具能力的人。', why: '了解 MCP Apps 能怎样融入自己的开发流程。' },
  'Expanding the Antigravity Plugin Ecosystem': { title: 'Antigravity 插件生态扩展，有哪些新玩法？', summary: '官方介绍插件生态的进展。想给自己的 AI 开发环境加能力，可以先看看新增的方向。', why: '从插件和工具组合里找可用的实践思路。' },
  'Leveling up game development for a good cause': { title: '用 Antigravity 做游戏：看看一次开发实践', summary: '这篇 Antigravity 官方分享以游戏开发为主题，适合从实际项目里找创作和开发思路。', why: '想做一个能看见、能玩的项目，可以从这类案例入手。' },
  'Gemini 4 Hydrogen and Orchestrator': { title: 'Gemini 4 Hydrogen 与 Orchestrator 来到 Antigravity', summary: '官方介绍模型和编排能力的更新。适合关注 AI 如何协助推进工程任务的人。', why: '把模型选择和任务组织放到同一个开发场景里看。' },
  'Gemini 4 Carbon and /swarm': { title: 'Gemini 4 Carbon 与 /swarm：Antigravity 的另一种工作方式', summary: '这条更新介绍 Carbon 和 /swarm。关注 AI 开发任务如何组织，可以点开官方说明。', why: '看看新模型和新的任务入口能怎样配合。' },
  'Google Antigravity for Knowledge Work': { title: 'Antigravity 开始覆盖知识工作，能用在哪？', summary: '官方分享 Antigravity 在知识工作中的方向。适合想把 AI 工具带进日常工作流程的人。', why: '从具体工作场景判断工具是否适合自己。' },
  'Voice mode in Antigravity': { title: 'Antigravity 语音模式：换一种方式推进工作', summary: '官方介绍 Antigravity 的语音交互更新。可以看看它如何融入开发和工作场景。', why: '想减少来回输入时，先了解新的交互方式。' },
  '5 developer tips for working with Gemini 4': { title: '用 Gemini 4 交付复杂任务，先看这 5 个技巧', summary: '官方视频分享计划模式、给任务设置验收方式、多模态参考和任务分工等实践。适合准备让模型协助工程任务的人。', why: '学会把复杂任务交给模型，并检查交付结果。' },
  'Google Antigravity in action: Building an offline wildlife field guide': { title: '用 Antigravity 做离线野外图鉴，真的跑在树莓派上', summary: '开发者展示用 Antigravity 和 Gemma 4 制作的离线动植物图鉴，运行在 Raspberry Pi 5 上。', why: '从一个看得见的成品，找自己的硬件或离线项目灵感。' },
  'Google Antigravity and Gemini 4: Creating an interactive MIDI mapped 3D world': { title: '让音乐驱动 3D 世界：Antigravity + Gemini 4 实操', summary: '视频展示把 3D 建模、合成器和 MIDI 映射组合成可交互的 Unity 场景。', why: '想做互动作品，这类完整案例更容易找到切入点。' },
  'Google Antigravity and Gemini 4: Building a custom groovebox on a $40 macro pad': { title: '一个 40 美元的宏键盘，变成音乐创作工具', summary: '创作者使用 Gemini 4 Carbon 和 Antigravity，把宏键盘改造成 groovebox 与合成器。', why: '看 AI 工具如何和手边的硬件一起产生作品。' },
  'Building with Gemini in Google Antigravity': { title: 'Gemini + Antigravity 能做什么？看官方动手演示', summary: '官方演示涵盖浏览器动画、多模态原型和代码库现代化等开发场景。', why: '先看实际能做出的东西，再决定自己的试用方向。' },
}

// 项目介绍依据仓库公开描述整理；未知仓库继续显示原始描述，不把模板当自动翻译。
const projectNotes: Record<string, ReadingNote> = {
  'n8n-io/n8n': { title: 'n8n-io/n8n', summary: '结合可视化流程与自定义代码的自动化平台，支持 AI 功能和多种服务集成。', why: '想把多个服务串成工作流程时，可以查看它的节点与部署方式。' },
  'avelino/awesome-go': { title: 'avelino/awesome-go', summary: '整理 Go 框架、库和软件的资源目录。', why: '做 Go 项目选工具时，可以按目录找到对应方向的项目。' },
  'ollama/ollama': { title: 'ollama/ollama', summary: '帮助运行和使用多种模型的项目，包括 Qwen、DeepSeek、Gemma 等。', why: '想尝试本地模型或模型服务时，可以从支持列表和运行文档开始。' },
  'Significant-Gravitas/AutoGPT': { title: 'Significant-Gravitas/AutoGPT', summary: '面向 AI 应用使用与构建的工具项目。', why: '关注 AI 智能体应用时，可以查看它的实际使用与构建文档。' },
  'f/prompts.chat': { title: 'f/prompts.chat', summary: '用于分享、发现和整理提示词的社区项目，仓库提供自部署方式。', why: '想找提示词案例或搭建内部资料入口时，可以看看它的内容组织。' },
  'langgenius/dify': { title: 'langgenius/dify', summary: '用于构建智能体工作流和知识检索流程的协作平台，支持多种模型与工具。', why: '做知识库或 AI 工作流应用时，可以查看其编排和部署说明。' },
  'open-webui/open-webui': { title: 'open-webui/open-webui', summary: '面向 AI 模型的使用界面，支持 Ollama 与 OpenAI API 等入口。', why: '需要给模型服务配一个使用界面时，可以从它开始了解。' },
  'github/spec-kit': { title: 'github/spec-kit', summary: '帮助开始使用规格驱动开发等流程的工具包。', why: '想在开发前明确需求与交付规格时，可以查看它的工作流程。' },
  'langchain-ai/langchain': { title: 'langchain-ai/langchain', summary: '面向 AI 智能体工程的开发平台。', why: '构建智能体应用时，可以从项目文档了解它支持的组件。' },
  'morluto/rea': { title: 'morluto/rea', summary: '使用 AI 智能体分析应用行为与原生二进制的开源工具。', why: '适合关注软件行为分析与底层研究的人。' },
  'openclaw/openclaw': { title: 'openclaw/openclaw', summary: '可在不同系统和平台使用的个人 AI 助手项目。', why: '想研究能实际执行任务的助手，可以从项目说明与部署文档开始。' },
  'obra/superpowers': { title: 'obra/superpowers', summary: '面向 AI 智能体的技能框架与软件开发工作方法。', why: '关注 AI 编程流程和任务组织时，可以看看它的技能设计。' },
  'NousResearch/hermes-agent': { title: 'NousResearch/hermes-agent', summary: 'Nous Research 的开源 AI 智能体项目，仓库定位为能持续成长的助手。', why: '适合研究智能体的使用方式和项目实现。' },
  'firecrawl/firecrawl': { title: 'firecrawl/firecrawl', summary: '为 AI 智能体连接网页与知识信息的开源基础设施。', why: '做资料采集或知识库应用时，可以查看它的数据获取接口。' },
}

export function discoveryGuide(item: NewsItem, locale: Locale) {
  const kind = item.kind || (item.source_id.startsWith('youtube-') ? 'tutorial' : item.source_id === 'antigravity' && !/gemini/i.test(item.title) ? 'tool' : 'model')
  const trusted = item.source_id === 'antigravity' || item.source_id === 'deepmind' || item.source_id === 'youtube-google-dev' || item.source_id === 'black-forest-labs'
  let note = locale === 'zh-CN' && trusted && Object.hasOwn(notes, item.title) ? notes[item.title] : undefined
  if (locale === 'zh-CN' && item.kind === 'project' && /^github-(?:ai|go|new)-projects$/.test(item.source_id) && Object.hasOwn(projectNotes, item.title)) note = projectNotes[item.title]
  if (locale === 'zh-CN' && item.source_id === 'bytedance-seed') {
    const model = item.title.match(/\b(?:Seedance|Seedream|Seed Audio)(?:\s+\d+(?:\.\d+)?)?/i)?.[0]
    if (model) {
      const direction = /seedance/i.test(model) ? '视频生成' : /seedream/i.test(model) ? '图像生成与编辑' : '音频创作'
      note = { title: `${model}：${direction}官方新动态`, summary: `字节 Seed 官方发布了 ${model} 的介绍。这条更新聚焦${direction}，具体功能与使用方式可查看原文。`, why: `关注${direction}时，可以从官方介绍核对使用入口与适用范围。` }
    }
  }
  const named = item.title.match(/\bClaude\s+(?:Opus|Sonnet|Haiku|Fable|Mythos)(?:\s+\d+(?:\.\d+)?)?/i)?.[0]
    || item.title.match(/\b(?:Seedance|Seedream|Seed Audio|FLUX)(?:\s+\d+(?:\.\d+)?)?/i)?.[0]
    || item.title.match(/\bGemini\s+\d+(?:\.\d+)?(?:\s+(?:Neon|Hydrogen|Carbon|Flash|Pro|Ultra))?/i)?.[0]
    || item.title.match(/\bGPT[- ]?\d+(?:\.\d+)?/i)?.[0]
  const introduced = item.kind === 'model' ? item.title.match(/^Introducing\s+([^:]+)(?::|$)/i)?.[1] : undefined
  const product = named || (introduced && introduced.length < 38 ? introduced : item.source_id === 'anthropic' ? 'Claude' : item.source_id === 'huggingface' ? 'Hugging Face' : /antigravity/i.test(item.title) ? 'Antigravity' : /codex/i.test(item.title) ? 'Codex' : item.source_id === 'deepmind' ? 'DeepMind' : 'AI')
  return { kind, product, title: note?.title || item.title, summary: note?.summary || item.summary, why: note?.why, hasNote: !!note }
}
