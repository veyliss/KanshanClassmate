import { useId, useRef, type RefObject } from 'react'
import type { Goal } from './api'
import { recentLessonFor, type RecentLesson } from './recentLessons'
import { Icon } from './Icon'
import './goal-navigation.css'

export function PathGoalList({ goals, selectedID, onSelect }: {
  goals: Goal[]
  selectedID: string
  onSelect: (id: string) => void
}) {
  const headingID = useId()
  return (
    <section className="path-goals" aria-labelledby={headingID}>
      <h2 id={headingID}>学习目标</h2>
      <ul className="path-goal-list">
        {goals.map(goal => {
          const completed = goal.steps.filter(step => step.completed).length
          const selected = goal.id === selectedID
          return (
            <li key={goal.id}>
              <button type="button" className="path-goal-option" aria-pressed={selected} title={goal.title}
                onClick={() => { if (!selected) onSelect(goal.id) }}>
                <span className="path-goal-title">{goal.title}</span>
                <span className="path-goal-progress">已完成 {completed} / {goal.steps.length} 个阶段</span>
                <Icon name={selected ? 'check' : 'chevronRight'} size={15} />
              </button>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

export function LearningGoalContext({ goal, goals, recentLessons, triggerRef, onSelect }: {
  goal: Goal
  goals: Goal[]
  recentLessons: ReadonlyMap<string, RecentLesson>
  triggerRef: RefObject<HTMLButtonElement | null>
  onSelect: (id: string) => void
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  const currentGoalOption = useRef<HTMLButtonElement>(null)
  const dialogID = useId()
  const titleID = useId()
  const name = <><Icon name="flag" size={14} /><span className="learning-goal-name">{goal.title}</span></>

  if (goals.length <= 1) return <p className="learning-goal-context" title={goal.title}>{name}</p>

  function open() {
    dialog.current?.showModal()
    currentGoalOption.current?.focus()
  }

  function select(id: string) {
    dialog.current?.close()
    if (id !== goal.id) onSelect(id)
  }

  return (
    <div className="learning-goal-context">
      <button type="button" className="learning-goal-open" ref={triggerRef}
        aria-label={`切换对话目标，当前是「${goal.title}」`} aria-haspopup="dialog" aria-controls={dialogID}
        title="切换对话目标" onClick={open}>
        {name}<Icon name="chevronDown" size={13} />
      </button>
      <dialog ref={dialog} className="learning-goal-dialog" id={dialogID} aria-labelledby={titleID}
        onClick={event => { if (event.target === event.currentTarget) event.currentTarget.close() }}>
        <div className="learning-goal-sheet">
          <header>
            <h2 id={titleID}>切换对话目标</h2>
            <button type="button" className="learning-goal-close" aria-label="关闭目标列表"
              onClick={() => dialog.current?.close()}><Icon name="x" size={18} /></button>
          </header>
          <ul className="learning-goal-list">
            {goals.map(item => {
              const selected = item.id === goal.id
              const recent = recentLessonFor(item, recentLessons)
              const next = item.steps.find(step => !step.completed)
              const stage = next ?? item.steps[0]
              const detail = recent ? `上次学习 · ${recent.title}` : stage ? `${next ? '接下来学' : '回顾'} · ${stage.title}` : '暂无学习阶段'
              return (
                <li key={item.id}>
                  <button type="button" aria-current={selected ? 'true' : undefined} ref={selected ? currentGoalOption : undefined}
                    onClick={() => select(item.id)}>
                    <span>
                      <strong>{item.title}</strong>
                      <small>{selected ? '当前对话' : detail}</small>
                    </span>
                    <Icon name={selected ? 'check' : 'arrowRight'} size={17} />
                  </button>
                </li>
              )
            })}
          </ul>
        </div>
      </dialog>
    </div>
  )
}
