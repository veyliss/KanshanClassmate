import type { Ref } from 'react'
import ReactMarkdown, { type Components } from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { sourceURL } from './api'
import './explore.css'

const answerComponents: Components = {
  a: ({ href, children }) => href ? <a href={href} target="_blank" rel="noopener noreferrer" data-learning-source>{children}</a> : <span>{children}</span>,
  table: ({ children }) => <div className="zhida-table" role="region" aria-label="回答中的表格，可横向滚动" tabIndex={0}><table>{children}</table></div>,
}

export function ZhidaAnswer({ text, ref }: { text: string; ref?: Ref<HTMLDivElement> }) {
  return <div className="zhida-response" ref={ref}>
    <ReactMarkdown remarkPlugins={[remarkGfm]} skipHtml disallowedElements={['img']} components={answerComponents}
      urlTransform={url => sourceURL(url) || ''}>{text}</ReactMarkdown>
  </div>
}
