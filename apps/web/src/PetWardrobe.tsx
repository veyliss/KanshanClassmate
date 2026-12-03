const outfits = [
  { id: 'none', label: '原本的样子', xp: 0 },
  { id: 'scarf', label: '松绿围巾', xp: 10 },
  { id: 'glasses', label: '琥珀眼镜', xp: 30 },
  { id: 'backpack', label: '旅行小书包', xp: 60 },
] as const

export type PetOutfit = typeof outfits[number]['id']

function outfitKey(userID: string) {
  return 'kanshan.pet.outfit.' + userID
}

export function readPetOutfit(userID: string): PetOutfit {
  try {
    const id = localStorage.getItem(outfitKey(userID))
    return outfits.find(item => item.id === id)?.id ?? 'none'
  } catch { return 'none' }
}

export function savePetOutfit(userID: string, outfit: PetOutfit) {
  try { localStorage.setItem(outfitKey(userID), outfit) } catch { /* Keep the current look in memory. */ }
}

export function isOutfitUnlocked(outfit: PetOutfit, xp: number | null) {
  return outfit === 'none' || (xp !== null && outfits.some(item => item.id === outfit && xp >= item.xp))
}

export function PetWardrobe({ equipped, xp, error, onEquip, onRetry }: {
  equipped: PetOutfit
  xp: number | null
  error: string
  onEquip: (outfit: PetOutfit) => void
  onRetry: () => void
}) {
  return <div className="pet-feature">
    <div className="pet-feature-heading">
      <h2>桌宠装扮</h2>
      {xp !== null && <span>{xp} XP</span>}
    </div>
    {error ? <div className="pet-feature-actions">
      <p role="status">学习经验暂不可用。</p>
      <button type="button" onClick={onRetry}>重试读取</button>
    </div> : xp === null && <p role="status">正在读取学习经验…</p>}
    <div className="pet-outfit-grid" role="group" aria-label="选择装扮">
      {outfits.map(item => {
        const unlocked = isOutfitUnlocked(item.id, xp)
        return <button key={item.id} type="button" aria-pressed={equipped === item.id} disabled={!unlocked}
          onClick={() => onEquip(item.id)}>
          <span className="pet-outfit-choice" data-outfit={item.id} aria-hidden="true" />
          <span><strong>{item.label}</strong><small>{equipped === item.id ? '已穿戴' : unlocked ? '可穿戴' : `${item.xp} XP 解锁`}</small></span>
        </button>
      })}
    </div>
  </div>
}
