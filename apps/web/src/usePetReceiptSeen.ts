import { useEffect, useEffectEvent, type RefObject } from 'react'

export function usePetReceiptSeen(elementRef: RefObject<HTMLElement | null>, pendingID: number | undefined, onSeen: (id: number) => void) {
  const markSeen = useEffectEvent(onSeen)

  useEffect(() => {
    const element = elementRef.current
    const scrollArea = element?.closest('.pet-panel-body')
    if (pendingID === undefined || !element || !scrollArea) return
    const document = element.ownerDocument
    const window = document.defaultView
    if (!window) return

    let visible = false
    const acknowledge = () => {
      if (visible && document.visibilityState === 'visible' && document.hasFocus()) markSeen(pendingID)
    }

    // The detached panel can render before its native window is ready to receive focus.
    const observer = new window.IntersectionObserver(entries => {
      visible = entries[entries.length - 1].intersectionRatio > 0
      acknowledge()
    }, { root: scrollArea, threshold: Number.EPSILON })
    observer.observe(element)
    window.addEventListener('focus', acknowledge)
    document.addEventListener('visibilitychange', acknowledge)
    return () => {
      observer.disconnect()
      window.removeEventListener('focus', acknowledge)
      document.removeEventListener('visibilitychange', acknowledge)
    }
  }, [elementRef, pendingID])
}
