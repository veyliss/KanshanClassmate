import type { Ref } from 'react'
import idleStill from '../../../assets/liu-kanshan/animations/idle-still.png'
import turnSheet from '../../../assets/liu-kanshan/animations/walk-turn.png'
import type { PetOutfit } from './PetWardrobe'

export type WalkPose = { travelled: number; facing: number; effort: number; look: number }

const spriteSize = 320
const strideWidth = 0.29
const stance = 0.56

function stepLeg(style: CSSStyleDeclaration, leg: 'near' | 'far', phase: number, length: number, bob: number, effort: number) {
  const swing = Math.max(0, (phase - stance) / (1 - stance))
  const reach = phase < stance ? 0.5 - phase / stance : swing * swing * (3 - 2 * swing) - 0.5
  // Through the stance, the foot moves backward by the same distance the window moves forward.
  const x = reach * strideWidth * spriteSize * stance * effort
  const y = length - bob - Math.sin(Math.PI * swing) ** 1.4 * 14 * effort
  style.setProperty(`--walk-${leg}-angle`, `${-Math.atan2(x, y)}rad`)
  style.setProperty(`--walk-${leg}-length`, `${Math.hypot(x, y) / length}`)
}

export function paintWalkPose(sprite: HTMLElement, pose: WalkPose) {
  const phase = (pose.travelled / strideWidth) % 1
  const bob = -2.8 * (1 - Math.cos(4 * Math.PI * phase)) * pose.effort
  const lean = (2.4 + 1.8 * Math.sin(2 * Math.PI * phase)) * pose.effort + pose.look
  const yaw = 1 - Math.abs(pose.facing)
  // The first four frames from look-around.gif progress from three-quarter view to front.
  const turnFrame = Math.min(3, Math.floor(yaw * 4))
  const style = sprite.style
  sprite.toggleAttribute('data-turning', yaw > 0.11)
  sprite.toggleAttribute('data-front', turnFrame === 3)
  style.setProperty('--walk-bob', `${bob / spriteSize * 100}%`)
  style.setProperty('--walk-lean', `${lean}deg`)
  style.setProperty('--walk-direction', pose.facing < 0 ? '-1' : '1')
  style.setProperty('--walk-turn-frame', `${-turnFrame * 100}%`)
  stepLeg(style, 'near', phase, 56, bob, pose.effort)
  stepLeg(style, 'far', (phase + 0.5) % 1, 51, bob, pose.effort)
}

export function PetWalkSprite({ outfit, ref }: { outfit?: PetOutfit; ref: Ref<HTMLSpanElement> }) {
  const accessory = outfit && outfit !== 'none' && <span className="pet-accessory" data-outfit={outfit} />
  return <span className="pet-walk-sprite" ref={ref} aria-hidden="true">
    <span className="pet-walk-profile">
      <img className="pet-walk-leg pet-walk-leg-far" src={idleStill} alt="" draggable={false} />
      <img className="pet-walk-leg pet-walk-leg-near" src={idleStill} alt="" draggable={false} />
      <span className="pet-walk-body">
        <img className="pet-walk-torso" src={idleStill} alt="" draggable={false} />
        {accessory}
      </span>
    </span>
    <span className="pet-walk-turn">
      <span className="pet-walk-turn-tile">
        <img src={turnSheet} alt="" draggable={false}
          onLoad={event => event.currentTarget.closest('.pet-walk-sprite')?.setAttribute('data-turn-ready', '')} />
      </span>
      {accessory}
    </span>
  </span>
}
