const assert = require('node:assert/strict')
const { test } = require('node:test')
const { fitPetIntoWorkArea, planWalk, planReturn, walkPosition } = require('../pet-walk.cjs')

const area = { x: -1000, y: 24, width: 900, height: 676 }
const bounds = { x: -244, y: 512, width: 110, height: 136 }
const duration = legs => legs.reduce((total, leg) => total + leg.duration, 0)

test('walks level with the motion facing forward, then stops and turns at home', () => {
  const route = planWalk(bounds, area)
  const finish = duration(route)
  let previous = walkPosition(route, 0)
  let sawLook = false
  const walkedBothWays = new Set()

  for (let time = 16; time < finish; time += 16) {
    const current = walkPosition(route, time)
    assert.equal(current.y, bounds.y)
    assert(current.x >= area.x && current.x + bounds.width <= area.x + area.width)
    if (current.phase === 'looking') {
      sawLook = true
      assert.equal(current.effort, 0)
    }
    if (current.x !== previous.x) {
      assert.equal(Math.sign(current.x - previous.x), current.phase === 'walking' ? -1 : 1)
      if (current.effort > 0) {
        assert.equal(current.facing, current.phase === 'walking' ? -1 : 1)
        walkedBothWays.add(current.phase)
      }
    }
    previous = current
  }

  assert(sawLook)
  assert.deepEqual(walkedBothWays, new Set(['walking', 'returning']))
  assert.deepEqual(walkPosition(route, finish), { x: bounds.x, y: bounds.y, done: true })
})

test('an early return starts at the current pose, brakes and turns before reversing', () => {
  const route = planWalk(bounds, area)
  const frame = walkPosition(route, 870)
  const comeback = planReturn(frame, bounds, frame)
  const first = walkPosition(comeback, 0, frame.travelled)
  assert.equal(first.phase, 'returning')
  for (const key of ['x', 'y', 'speed', 'facing', 'travelled', 'effort']) {
    assert(Math.abs(first[key] - frame[key]) < 1e-9, `${key} carries through the return request`)
  }

  const braking = walkPosition(comeback, comeback[0].duration / 2, frame.travelled)
  assert(braking.x < frame.x)
  assert(braking.speed > 0 && braking.speed < frame.speed)
  const turning = walkPosition(comeback, comeback[0].duration + comeback[1].duration / 2, frame.travelled)
  assert.equal(turning.speed, 0)
  assert(Math.abs(turning.facing) < 1e-9)
  assert.deepEqual(walkPosition(comeback, duration(comeback)), { x: bounds.x, y: bounds.y, done: true })
})

test('returning from a glance keeps the pose and the stationary foot position', () => {
  const route = planWalk(bounds, area)
  const glanceIndex = route.findIndex(leg => leg.kind === 'look')
  const frame = walkPosition(route, duration(route.slice(0, glanceIndex)) + route[glanceIndex].duration / 4)
  assert(frame.look > 0)

  const comeback = planReturn(frame, bounds, frame)
  const first = walkPosition(comeback, 0, frame.travelled)
  for (const key of ['x', 'y', 'facing', 'look', 'travelled']) assert.equal(first[key], frame[key])

  const halfway = walkPosition(comeback, comeback[0].duration / 2, frame.travelled)
  assert.equal(halfway.x, frame.x)
  assert.equal(halfway.look, frame.look / 2)
  assert.deepEqual(walkPosition(comeback, duration(comeback)), { x: bounds.x, y: bounds.y, done: true })
})

test('a work area with no room to move stays at the fitted starting point', () => {
  const narrow = { x: 100, y: 100, width: 110, height: 136 }
  const fitted = fitPetIntoWorkArea(bounds, narrow)
  const route = planWalk(bounds, narrow)
  const frame = walkPosition(route, 300)
  assert.equal(frame.x, fitted.x)
  assert.equal(frame.y, fitted.y)
  assert.equal(frame.effort, 0)
  assert.deepEqual(walkPosition(route, duration(route)), { x: fitted.x, y: fitted.y, done: true })
})

test('the optional longer walk pauses twice, stays on screen and returns to its start', () => {
  const route = planWalk(bounds, area, 'roam')
  assert.equal(route.filter(leg => leg.phase === 'looking').length, 2)
  assert(Math.max(...route.map(leg => Math.abs(leg.to.x - bounds.x))) > 128)
  for (let time = 0; time < duration(route); time += 16) {
    const frame = walkPosition(route, time)
    assert(frame.x >= area.x && frame.x + bounds.width <= area.x + area.width)
  }
  assert.deepEqual(walkPosition(route, duration(route)), { x: bounds.x, y: bounds.y, done: true })
})
