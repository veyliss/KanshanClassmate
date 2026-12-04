import { sourceURL, type Source } from './api'
import { Icon } from './Icon'

export function Sources({ sources, numbers }: { sources: Source[]; numbers?: number[] }) {
  if (!sources.length) return null
  return (
    <details className="learning-space-sources">
      <summary><Icon name="book" size={15} />{sources.length} 条参考资料<Icon name="chevronDown" size={14} /></summary>
      <ol>
        {sources.map((source, index) => {
          const href = sourceURL(source.url)
          const site = href ? new URL(href).hostname.replace(/\.$/, '') : null
          const title = source.title || '原文'
          return (
            <li key={source.id}>
              <div className="learning-space-source-heading">
                <div className="learning-space-source-identity">
                  <strong><span className="learning-space-source-number">[{numbers?.[index] ?? index + 1}]</span> {title}</strong>
                  {source.knowledge_base && <small className="learning-space-source-library">知识库 · {source.knowledge_base}</small>}
                  {site && <small className="learning-space-source-site">{site}</small>}
                </div>
                {href && <a href={href} data-learning-source target="_blank" rel="noopener noreferrer" aria-label={`阅读原文 ${title}`}>阅读原文</a>}
              </div>
              {source.excerpt && <p>{source.excerpt}</p>}
            </li>
          )
        })}
      </ol>
    </details>
  )
}
