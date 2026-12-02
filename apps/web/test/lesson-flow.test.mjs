import assert from 'node:assert/strict'
import test from 'node:test'
import { parseArrowFlow, parseFlowFence } from '../src/lessonFlow.ts'

const raw = '```flow\n提出问题 | 明确需求\n检索文档\n生成回答 | 根据资料组织语言\n```'

test('accepts closed Markdown fences and preserves node text and order', () => {
  const expected = [
    { title: '提出问题', note: '明确需求' },
    { title: '检索文档', note: undefined },
    { title: '生成回答', note: '根据资料组织语言' },
  ]
  assert.deepEqual(parseFlowFence(raw), expected)
  assert.deepEqual(parseFlowFence(raw.replaceAll('```', '~~~~').replaceAll('\n', '\r\n')), expected)
  assert.deepEqual(parseFlowFence(raw.replace(/```$/, '````')), expected)
  assert.deepEqual(parseFlowFence('```flow\nmain.go | 使用 UTF-8 编码，设置 GOOS=linux。\nfmt.Println | 打印 C# 示例\nC# | 完成\n```'), [
    { title: 'main.go', note: '使用 UTF-8 编码，设置 GOOS=linux。' },
    { title: 'fmt.Println', note: '打印 C# 示例' },
    { title: 'C#', note: '完成' },
  ])
})

test('leaves unfinished, oversized, or unrecognized blocks as source', () => {
  for (const text of [
    raw.slice(0, -1), raw.replace(/```$/, '~~~'), raw.replace('```flow', '````flow'),
    raw.replace('```flow', '```js'), raw.replace('```flow', '```flow extra'),
    raw.replace('检索文档', 'A | B | C'), raw.replace('检索文档', ''), raw.replace('检索文档', '文字 | '),
    raw.replace('检索文档', '<b>节点</b>'), raw.replace('检索文档', '隐形\u202e节点'),
    raw.replace('检索文档', 'a'.repeat(33)), raw.replace('明确需求', 'a'.repeat(97)),
    '```flow\n单个节点\n```', '```flow\n一\n二\n三\n四\n五\n六\n```',
    raw + 'x'.repeat(1001),
  ]) assert.equal(parseFlowFence(text), undefined, text.slice(0, 128))
})

test('enhances only isolated short arrow chains', () => {
  assert.deepEqual(parseArrowFlow('提出问题 → 检索文档 → 生成回答'), [
    { title: '提出问题' }, { title: '检索文档' }, { title: '生成回答' },
  ])
  for (const text of ['甲→乙', '甲→→丙', '甲→乙→', '1→2→3', '甲→乙→丙。', '甲→乙\n→丙', '甲→乙→<b>', '甲→乙→丙→丁→戊→己']) {
    assert.equal(parseArrowFlow(text), undefined, text)
  }
})
