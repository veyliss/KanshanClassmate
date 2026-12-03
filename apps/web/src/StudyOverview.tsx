import { useEffect, useRef, useState } from 'react'
import { Icon } from './Icon'
import type { Goal, Home, PathVersion } from './api'
import type { RecentLesson } from './recentLessons'
import { PathAdjustment } from './PathAdjustment'
import { LearningBranches } from './LearningBranches'
import mountainJournal from './assets/mountain-journal.jpg'

export function Cover({ goal, recentLesson, onResume, onLearn }: {
  goal: Goal | null
  recentLesson: RecentLesson | null
  onResume: () => void
  onLearn: (id: string) => void
}) {
  const next = goal?.steps.find(item => !item.completed)
  const stage = next || goal?.steps[0]
  const pending = goal?.pending_milestones?.length || 0
  return <section className={'journal-cover' + (goal ? ' has-goal' : '')}>
    <img className="journal-landscape" src={mountainJournal} alt="" fetchPriority="high" />
    <div className="cover-copy">
      <span className="cover-note"><Icon name={goal ? 'flag' : 'book'} size={16} />{goal
        ? (recentLesson ? '上次学习' : next ? '接下来学' : pending ? '当前一段已学完' : '已完成的路径') : '刘看山的手记'}</span>
      <h2>{goal ? (recentLesson?.title || stage?.title || goal.title) : '今天想学点什么？'}</h2>
      <p>{goal ? (recentLesson?.branchID && recentLesson.stageTitle ? `${goal.title} › ${recentLesson.stageTitle}` : goal.title) : '写下你的好奇，一起找到第一步。'}</p>
      {recentLesson ? <div className="cover-actions">
        <button type="button" className="cover-continue" onClick={onResume}>继续上次对话<Icon name="arrowRight" size={16} /></button>
        {next && (recentLesson.branchID || next.id !== recentLesson.stepID || recentLesson.version !== null) &&
          <button type="button" className="cover-next" title={next.title} onClick={() => onLearn(next.id)}>{recentLesson.branchID ? '继续主线' : '接下来学'}<Icon name="chevronRight" size={15} /></button>}
      </div> : stage && <div className="cover-actions">
        <button type="button" className="cover-continue" onClick={() => onLearn(stage.id)}>
          {next ? '学习这一阶段' : '回顾学习'}<Icon name="arrowRight" size={16} />
        </button>
      </div>}
    </div>
  </section>
}

export function Progress({ goal }: { goal: Goal }) {
  const completed = goal.steps.filter(item => item.completed).length
  const pending = goal.pending_milestones?.length || 0
  return <div className="goal-progress">
    <div><span>{pending ? '已规划进度' : '学习进度'}</span><span><strong>{completed}</strong> / {goal.steps.length} 个阶段</span></div>
    <progress value={completed} max={Math.max(goal.steps.length, 1)} aria-label={goal.title + '的学习进度'} />
    {pending > 0 && <small>还有 {pending} 个里程碑待细化</small>}
  </div>
}

export function FootprintSummary({ home, onOpen }: { home: Home; onOpen: () => void }) {
  const completed = home.goals.reduce((sum, goal) => sum + goal.steps.filter(step => step.completed).length, 0)
  return <section className="footprint-summary">
    <div className="section-label"><Icon name="footprints" /><h2>学习足迹</h2></div>
    <dl><div><dt>学习目标</dt><dd>{home.goals.length}</dd></div>
      <div><dt>已完成阶段</dt><dd>{completed}</dd></div>
      <div><dt>累计经验</dt><dd>{home.total_xp} <small>XP</small></dd></div></dl>
    <button type="button" className="text-button" onClick={onOpen}>成长记录<Icon name="chevronRight" size={14} /></button>
  </section>
}

export function Roadmap({ goal, initialStepID, onLearn, onNew, onLearnHistory, onOpenBranch, onPathChanged, onUnauthorized }: {
  goal: Goal
  initialStepID: string | null
  onLearn: (id: string) => void
  onNew: () => void
  onLearnHistory: (stepID: string, version: PathVersion) => void
  onOpenBranch: (stepID: string, branchID: string, version?: PathVersion) => void
  onPathChanged: () => Promise<void>
  onUnauthorized: (cause: unknown) => Promise<void>
}) {
  const next = goal.steps.find(item => !item.completed)
  const [expanded, setExpanded] = useState<string | null>(() =>
    goal.steps.find(item => item.id === initialStepID)?.id || next?.id || goal.steps[0]?.id || null)
  const version = useRef(goal.path_version)
  useEffect(() => {
    const changed = version.current !== goal.path_version
    version.current = goal.path_version
    setExpanded(current => changed || (current && !goal.steps.some(step => step.id === current))
      ? next?.id || goal.steps[0]?.id || null : current)
  }, [goal.path_version, goal.steps, next?.id])
  return <section className="roadmap-view">
    <div className="path-overview">
      <div className="path-overview-copy">
        <span className="section-kicker"><Icon name="route" size={16} />路径第 {goal.path_version} 版</span>
        <h2>{goal.title}</h2>
      </div>
      <Progress goal={goal} />
    </div>
    <div className="section-heading"><div className="section-label"><Icon name="flag" /><h2>学习阶段</h2></div>
      <button type="button" className="text-button" onClick={onNew}><Icon name="plus" size={15} />新建目标</button>
    </div>
    <ol className="roadmap">
      {goal.steps.map((step, index) => {
        const current = step.id === next?.id
        const open = expanded === step.id
        return <li key={step.id} className={step.completed ? 'completed' : current ? 'current' : ''} aria-current={current ? 'step' : undefined}>
          <span className="step-number" aria-label={'第 ' + (index + 1) + ' 阶段'}>{step.completed ? <Icon name="check" size={17} /> : String(index + 1).padStart(2, '0')}</span>
          <div className="step-body">
            <h3><button type="button" className="step-summary" aria-expanded={open} aria-controls={'details-' + step.id}
              onClick={() => setExpanded(open ? null : step.id)}>
              <span><small className="step-status">{step.completed ? '已完成' : current ? '接下来学' : '待学习'}</small><strong>{step.title}</strong></span>
              {!open && (step.branch_count || 0) > 0 && <span className="step-branch-count">{step.branch_count} 条分支</span>}
              <Icon name="chevronDown" size={17} />
            </button></h3>
            <div hidden={!open} id={'details-' + step.id} className="step-detail">
              <p>{step.description}</p>
              <button type="button" className={(current ? 'primary' : 'secondary') + ' path-current-learn'} data-step-id={step.id} onClick={() => onLearn(step.id)}>
                {step.completed ? '回顾这一阶段' : '学习这一阶段'}<Icon name="arrowRight" size={16} />
              </button>
              {open && <LearningBranches goalID={goal.id} parentID={step.id} count={step.branch_count || 0}
                onOpen={id => onOpenBranch(step.id, id)} onUnauthorized={onUnauthorized} />}
            </div>
          </div>
        </li>
      })}
    </ol>
    <PathAdjustment key={goal.id} goal={goal} onLearn={onLearn} onLearnHistory={onLearnHistory} onOpenBranch={onOpenBranch}
      onPathChanged={onPathChanged} onUnauthorized={onUnauthorized} />
  </section>
}
