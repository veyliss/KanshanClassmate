export type FlowStep = { title: string; note?: string }

// The diagram vocabulary is limited to text. Unrecognized syntax stays in Markdown.
const plainText = /^[\p{L}\p{M}\p{N}\p{P}\p{Zs}+=＋＝$×÷±≈≥≤°]+$/u
const arrowLabel = /^[\p{L}\p{M}\p{N} ()（）+%·/_-]+$/u

export function parseFlowFence(raw: string): FlowStep[] | undefined {
  if (raw.length > 1000) return
  const lines = raw.split(/\r\n|\r|\n/)
  if (lines.length < 4 || lines.length > 7) return
  const opening = /^ {0,3}(`{3,}|~{3,})[ \t]*flow[ \t]*$/.exec(lines[0])?.[1]
  const closing = /^ {0,3}(`{3,}|~{3,})[ \t]*$/.exec(lines[lines.length - 1])?.[1]
  if (!opening || !closing || closing[0] !== opening[0] || closing.length < opening.length) return

  const steps: FlowStep[] = []
  for (const line of lines.slice(1, -1)) {
    const fields = line.split('|').map(field => field.trim())
    const [title, note] = fields
    if (fields.length > 2 || !title || title.length > 32 || !plainText.test(title) || !/[\p{L}\p{N}]/u.test(title)) return
    if (note !== undefined && (!note || note.length > 96 || !plainText.test(note))) return
    steps.push({ title, note })
  }
  return steps
}

// Enhance only a complete, isolated chain. Paragraphs containing markup or sentences stay untouched.
export function parseArrowFlow(text: string): FlowStep[] | undefined {
  if (text.length > 150 || !text.includes('→') || /[\r\n]/.test(text)) return
  const parts = text.split('→').map(label => label.trim())
  if (parts.length < 3 || parts.length > 5) return
  if (parts.some(label => label.length > 20 || !arrowLabel.test(label) || !/\p{L}/u.test(label))) return
  return parts.map(title => ({ title }))
}
