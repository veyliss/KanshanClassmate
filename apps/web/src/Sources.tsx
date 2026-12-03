import { sourceURL, type Source } from './api'
import { Icon } from './Icon'

export function Sources({ sources }: { sources: Source[] }) {
  if (!sources.length) return null
  return (
    <details className="learning-space-sources">
      <summary><Icon name="book" size={15} />{sources.length} 条参考资料<Icon name="chevronDown" size={14} /></summary>
      <ul>
        {sources.map(source => {
          const href = sourceURL(source.url)
          const site = href ? new URL(href).hostname.replace(/\.$/, '') : null
          const title = source.title || '原文'
          return (
            <li key={source.id}>
              <div className="learning-space-source-heading">
                <div className="learning-space-source-identity">
                  <strong>{title}</strong>
                  {site && <small>{site}</small>}
                </div>
                {href && <a href={href} data-learning-source target="_blank" rel="noopener noreferrer" aria-label={`阅读原文 ${title}`}>阅读原文</a>}
              </div>
              {source.excerpt && <p>{source.excerpt}</p>}
            </li>
          )
        })}
      </ul>
    </details>
  )
}
