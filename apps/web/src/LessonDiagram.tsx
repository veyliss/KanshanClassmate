import { useId, useState, type ReactNode } from 'react'
import { Icon } from './Icon'
import type { FlowStep } from './lessonFlow'
import './lesson-diagram.css'

export function LessonDiagram({ steps, source, children }: { steps: FlowStep[]; source: string; children: ReactNode }) {
  const [showSource, setShowSource] = useState(false)
  const bodyId = useId()
  return (
    <figure className="lesson-diagram">
      <figcaption className="lesson-diagram-head">
        <span><Icon name="route" size={16} />流程图解</span>
        <button type="button" aria-controls={bodyId} onClick={() => setShowSource(previous => !previous)}>
          {showSource ? '返回图解' : '查看原文'}
        </button>
      </figcaption>
      <div id={bodyId}>
        {showSource ? (
          <div className="lesson-diagram-source"><pre tabIndex={0} aria-label="图解原文">{source}</pre>{children}</div>
        ) : (
          <ol className="lesson-flow" aria-label="流程步骤" role="list">
            {steps.map((step, index) => (
              <li key={index}>
                <span className="lesson-flow-index" aria-hidden="true">{index + 1}</span>
                <div className="lesson-flow-text"><strong>{step.title}</strong>{step.note && <span>{step.note}</span>}</div>
              </li>
            ))}
          </ol>
        )}
      </div>
    </figure>
  )
}
