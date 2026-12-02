import portrait from '../../../assets/liu-kanshan/animations/idle-still.png'
import './mascot.css'

/** The surrounding name or control labels this decorative portrait. */
export function MascotMark() {
  return <span className="mascot-mark" aria-hidden="true"><img src={portrait} alt="" /></span>
}

export function ReplySignature({ onOpen }: { onOpen: () => void }) {
  return <button type="button" className="reply-signature" aria-label="刘看山，查看学习伙伴"
    aria-haspopup="dialog" title="查看刘看山" onClick={onOpen}>
    <MascotMark /><span>刘看山</span>
  </button>
}
