import { useRef, useState, type RefObject, type FormEvent } from 'react'
import { Icon, type IconName } from './Icon'

const suggestions: { title: string; subject: string; icon: IconName }[] = [
  { title: '从零理解 RAG', subject: '人工智能', icon: 'layers' },
  { title: '学会 Go 并发编程', subject: '编程开发', icon: 'code' },
  { title: '入门机器学习', subject: '数据科学', icon: 'network' },
]

export function GoalForm({ title, onTitle, onSubmit, creating, inputRef, error, offeredTopic, onDismissTopic }: {
  title: string; onTitle: (value: string) => void; onSubmit: (event: FormEvent) => void
  creating: boolean; inputRef: RefObject<HTMLTextAreaElement | null>; error: string
  offeredTopic: string | null; onDismissTopic: () => void
}) {
  const [exampleReplacement, setExampleReplacement] = useState<string | null>(null)
  const replacement = offeredTopic ?? exampleReplacement
  const lastExample = useRef('')

  function clearReplacement() {
    setExampleReplacement(null)
    onDismissTopic()
  }

  function fillExample(example: string) {
    lastExample.current = example
    clearReplacement()
    onTitle(example)
    inputRef.current?.focus()
  }

  function chooseExample(example: string) {
    if (!title.trim() || title === lastExample.current || title === example) fillExample(example)
    else {
      onDismissTopic()
      setExampleReplacement(example)
    }
  }

  function keepDraft() {
    clearReplacement()
    inputRef.current?.focus()
  }

  const replacementPrompt = replacement && <div className="topic-replacement" key={replacement} role="group" aria-labelledby="goal-replacement-note"
    onKeyDown={event => { if (event.key === 'Escape') { event.preventDefault(); keepDraft() } }}>
    <p id="goal-replacement-note">把已写的目标替换为「{replacement}」？</p>
    <div>
      <button type="button" autoFocus aria-describedby="goal-replacement-note" onClick={keepDraft}>保留草稿</button>
      <button type="button" className="primary" onClick={() => fillExample(replacement)}>替换目标</button>
    </div>
  </div>

  return <div className="goal-entry">
    <form className="goal-form" onSubmit={event => { clearReplacement(); onSubmit(event) }} aria-busy={creating}>
      <div className="section-label"><Icon name="pencil" /><h2><label htmlFor="goal">新建学习目标</label></h2></div>
      <p id="goal-hint">看山会把你的目标拆成 3 至 5 个阶段。</p>
      {offeredTopic && replacementPrompt}
      <div className="goal-editor">
        <textarea ref={inputRef} id="goal" value={title} maxLength={500} rows={3} required
          aria-describedby="goal-hint" disabled={creating}
          placeholder="比如，用自己的笔记做一个问答助手…"
          onChange={event => {
            lastExample.current = ''
            clearReplacement()
            onTitle(event.target.value)
          }} />
        <div className="goal-editor-tools">
          <span className="character-count">{title.length} / 500</span>
          <button className="primary" type="submit" disabled={creating || !title.trim()}>
            {creating ? <><span className="loading-mark" />正在生成路径</> : <>生成学习路径<Icon name="arrowRight" size={16} /></>}
          </button>
        </div>
      </div>
      {error && <p className="goal-error" role="alert">{error} 目标已保留，可以重新生成。</p>}
    </form>
    <section className="inspiration">
      <div className="section-label"><Icon name="compass" /><h2>找点灵感</h2><span className="topic-hint">选择示例</span></div>
      <div className="topic-list">
        {suggestions.map(suggestion => <button type="button" key={suggestion.title} disabled={creating}
          onClick={() => chooseExample(suggestion.title)}>
          <span className="topic-icon"><Icon name={suggestion.icon} size={18} /></span>
          <span><small>{suggestion.subject}</small><strong>{suggestion.title}</strong></span>
          <Icon name="plus" size={15} />
        </button>)}
      </div>
      {!offeredTopic && replacementPrompt}
    </section>
  </div>
}
