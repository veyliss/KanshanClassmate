function clamp(value, min, max) {
  return Math.max(min, Math.min(value, max))
}

function fitPetIntoWorkArea(bounds, area) {
  return {
    ...bounds,
    x: clamp(bounds.x, area.x, Math.max(area.x, area.x + area.width - bounds.width)),
    y: clamp(bounds.y, area.y, Math.max(area.y, area.y + area.height - bounds.height)),
  }
}

function leg(from, to, phase = 'walking') {
  const distance = Math.hypot(to.x - from.x, to.y - from.y)
  return { from, to, phase, duration: distance ? clamp(distance * 6, 260, 1700) : 0 }
}

function walkAlongEdge(bounds, area) {
  const insetX = clamp(Math.floor((area.width - bounds.width) / 2), 0, 10)
  const insetY = clamp(Math.floor((area.height - bounds.height) / 2), 0, 10)
  const left = area.x + insetX
  const right = Math.max(left, area.x + area.width - bounds.width - insetX)
  const top = area.y + insetY
  const bottom = Math.max(top, area.y + area.height - bounds.height - insetY)
  const start = fitPetIntoWorkArea(bounds, area)
  const x = clamp(start.x, left, right)
  const y = clamp(start.y, top, bottom)
  const edgeX = x - left < right - x ? left : right
  const edgeY = y - top < bottom - y ? top : bottom
  const horizontal = Math.abs(y - edgeY) <= Math.abs(x - edgeX)
  const edge = horizontal ? { x, y: clamp(edgeY, y - 48, y + 48) } : { x: clamp(edgeX, x - 48, x + 48), y }
  const turn = horizontal
    ? { x: clamp(x + (right - x >= x - left ? 136 : -136), left, right), y: edge.y }
    : { x: edge.x, y: clamp(y + (bottom - y >= y - top ? 136 : -136), top, bottom) }

  return [
    leg(start, edge), leg(edge, turn), { from: turn, to: turn, duration: 1170, phase: 'looking' },
    leg(turn, edge, 'returning'), leg(edge, start, 'returning'),
  ]
}

function walkPosition(legs, elapsed) {
  for (const { from, to, duration, phase } of legs) {
    if (elapsed < duration) {
      const progress = elapsed / duration
      const eased = progress * progress * (3 - 2 * progress)
      return {
        x: Math.round(from.x + (to.x - from.x) * eased),
        y: Math.round(from.y + (to.y - from.y) * eased),
        phase,
        done: false,
      }
    }
    elapsed -= duration
  }
  const { x, y } = legs.at(-1).to
  return { x, y, done: true }
}

module.exports = { fitPetIntoWorkArea, leg, walkAlongEdge, walkPosition }
