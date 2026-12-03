import { sourceURL, type Source } from './api'
import { Icon } from './Icon'

export function Sources({ sources }: { sources: Source[] }) {
  if (!sources.length) return null
  return (
    <details className="learning-space-sources">
      <summary><Icon name="book" size={15} />{sources.length} 篇知乎参考<Icon name="chevronDown" size={14} /></summary>
      <ul>
        {sources.map(source => {
          const href = sourceURL(source.url)
          return (
            <li key={source.id}>
              <div className="learning-space-source-heading">
                <strong>{source.title || '知乎原文'}</strong>
                {href && <a href={href} target="_blank" rel="noopener noreferrer" aria-label={`阅读原文：${source.title || '知乎原文'}`}>阅读原文</a>}
              </div>
              {source.excerpt && <p>{source.excerpt}</p>}
            </li>
          )
        })}
      </ul>
    </details>
  )
}
