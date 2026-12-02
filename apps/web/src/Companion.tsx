import idle from '../../../assets/liu-kanshan/animations/idle.gif'
import thinking from '../../../assets/liu-kanshan/animations/use-computer.gif'
import encouraging from '../../../assets/liu-kanshan/animations/wave.gif'
import sleepy from '../../../assets/liu-kanshan/animations/doze.gif'
import happy from '../../../assets/liu-kanshan/animations/dribble.gif'
import curious from '../../../assets/liu-kanshan/animations/sway.gif'
import still from '../../../assets/liu-kanshan/animations/idle-still.png'
import type { CompanionState } from './api'

const images = { idle, thinking, encouraging, sleepy, happy, curious }
const labels = { idle: '今天也一起学一点。', thinking: '让我想一想…', encouraging: '慢慢来，我们换个方式。', sleepy: '休息一下，下次接着来。', happy: '又向前走了一步！', curious: '发现了一些值得探索的内容。' }

export function Companion({ state }: { state: CompanionState }) {
  return <div className="companion">
    <picture>
      <source media="(prefers-reduced-motion: reduce)" srcSet={still} />
      <img src={images[state]} alt={`刘看山，${labels[state]}`} width="320" height="320" />
    </picture>
    <p role="status">{labels[state]}</p>
  </div>
}
