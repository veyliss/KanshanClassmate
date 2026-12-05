function clamp(value, min, max) {
  return Math.max(min, Math.min(value, max))
}

const lapLength = 128
const roamLength = 272
const pace = 0.083 // screen pixels per millisecond
const rampTime = 185
const turnTime = 280

function fitPetIntoWorkArea(bounds, area) {
  return {
    ...bounds,
    x: clamp(bounds.x, area.x, Math.max(area.x, area.x + area.width - bounds.width)),
    y: clamp(bounds.y, area.y, Math.max(area.y, area.y + area.height - bounds.height)),
  }
}

function stride(from, to, phase) {
  const length = Math.abs(to.x - from.x)
  return { kind: 'stride', from, to, phase, length, facing: Math.sign(to.x - from.x), duration: length ? length / pace + rampTime : 0 }
}

function turn(at, fromFacing, facing, phase, fromLook = 0) {
  const duration = turnTime * Math.max(Math.abs(facing - fromFacing) / 2, Math.abs(fromLook) / 12)
  return { kind: 'turn', from: at, to: at, phase, length: 0, fromFacing, facing, fromLook, duration }
}

function homeward(at, start, facing, look = 0) {
  const homeFacing = Math.sign(start.x - at.x) || 1
  return [turn(at, facing, homeFacing, 'returning', look), stride(at, start, 'returning'), turn(start, homeFacing, 1, 'returning')]
}

function planWalk(bounds, area, range = 'near') {
  const start = fitPetIntoWorkArea(bounds, area)
  const left = start.x - area.x
  const right = Math.max(0, area.x + area.width - bounds.width - start.x)
  const facing = right >= left ? 1 : -1
  const space = Math.max(left, right)
  const roaming = range === 'roam'
  const length = Math.min(roaming ? roamLength : lapLength, Math.max(0, Math.floor(space - 8)))
  const destination = { x: start.x + facing * length, y: start.y }
  const look = { kind: 'look', from: destination, to: destination, phase: 'looking', duration: 680, length: 0, facing: length ? facing : 1 }
  if (!length) return [look]
  const outbound = [stride(start, destination, 'walking')]
  if (roaming && length > lapLength) {
    const stop = { x: start.x + facing * Math.round(length * .48), y: start.y }
    outbound.splice(0, 1, stride(start, stop, 'walking'), { ...look, from: stop, to: stop, duration: 800 },
      stride(stop, destination, 'walking'))
  }
  return [
    turn(start, 1, facing, 'walking'), ...outbound, look,
    ...homeward(destination, start, facing),
  ]
}

function planReturn(at, start, frame) {
  const length = Math.floor(Math.min(frame.remaining, frame.speed * rampTime / 2))
  if (!length) return homeward(at, start, frame.facing, frame.look)
  const stop = { x: at.x + Math.sign(frame.facing) * length, y: at.y }
  const brake = {
    kind: 'brake', from: at, to: stop, phase: 'returning', length,
    duration: 2 * length / frame.speed, facing: frame.facing, effort: frame.effort,
  }
  return [brake, ...homeward(stop, start, frame.facing)]
}

function smooth(value) {
  return value * value * (3 - 2 * value)
}

function sampleLeg(leg, elapsed) {
  const { kind, length, duration, facing } = leg
  const progress = elapsed / duration
  const sample = { distance: 0, speed: 0, effort: 0, facing, look: 0 }
  if (kind === 'turn') {
    const eased = smooth(progress)
    return { ...sample, facing: leg.fromFacing + (facing - leg.fromFacing) * eased, look: leg.fromLook * (1 - eased) }
  }
  if (kind === 'look') {
    const glance = Math.sin(Math.PI * progress)
    return { ...sample, facing: facing * (1 - 0.27 * glance), look: Math.sin(2 * Math.PI * progress) * 3 }
  }
  if (kind === 'brake') {
    return { ...sample, distance: length * progress * (2 - progress), speed: 2 * length / duration * (1 - progress),
      effort: leg.effort * (1 - smooth(progress)) }
  }

  // Ease the velocity at each end while keeping a steady pace through the middle.
  const ramp = Math.min(rampTime, duration / 2)
  const rate = length / (duration - ramp)
  const remaining = duration - elapsed
  let distance = (elapsed - ramp / 2) * rate
  let speed = rate
  if (elapsed < ramp) {
    speed = rate * elapsed / ramp
    distance = speed * elapsed / 2
  } else if (remaining < ramp) {
    speed = rate * remaining / ramp
    distance = length - speed * remaining / 2
  }
  const effort = smooth(clamp(Math.min(distance, length - distance) / 9, 0, 1))
  return { ...sample, distance, speed, effort }
}

function walkPosition(legs, elapsed, travelled = 0) {
  for (const leg of legs) {
    if (elapsed < leg.duration) {
      const sample = sampleLeg(leg, elapsed)
      const { from, to, phase, length } = leg
      const progress = length ? sample.distance / length : 0
      return {
        x: Math.round(from.x + (to.x - from.x) * progress), y: from.y, phase, done: false,
        facing: sample.facing, look: sample.look, effort: sample.effort, speed: sample.speed,
        travelled: travelled + sample.distance, remaining: length - sample.distance,
      }
    }
    elapsed -= leg.duration
    travelled += leg.length
  }
  const { x, y } = legs.at(-1).to
  return { x, y, done: true }
}

module.exports = { fitPetIntoWorkArea, planWalk, planReturn, walkPosition }
