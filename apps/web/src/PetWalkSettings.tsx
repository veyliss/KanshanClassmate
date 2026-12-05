export const idleDelayMin = 30_000
export const idleDelayMax = 60_000

export const autoWalkFrequencies = {
  low: { label: '少一点', gestures: 8 },
  normal: { label: '适中', gestures: 4 },
  high: { label: '多一点', gestures: 2 },
} as const

type WalkFrequency = keyof typeof autoWalkFrequencies
export type AutoWalkPreferences = { enabled: boolean; frequency: WalkFrequency; range: 'near' | 'roam' }

const choices = Object.keys(autoWalkFrequencies) as WalkFrequency[]
const storageKey = 'kanshan.pet.auto-walk'
const defaults: AutoWalkPreferences = { enabled: false, frequency: 'normal', range: 'near' }

export function readAutoWalkPreferences(): AutoWalkPreferences {
  try {
    const saved = JSON.parse(localStorage.getItem(storageKey) || 'null')
    const frequency = saved?.frequency
    return {
      enabled: typeof saved?.enabled === 'boolean' ? saved.enabled : defaults.enabled,
      frequency: typeof frequency === 'string' && Object.hasOwn(autoWalkFrequencies, frequency)
        ? frequency as WalkFrequency : defaults.frequency,
      range: saved?.range === 'roam' ? 'roam' : defaults.range,
    }
  } catch { return defaults }
}

export function saveAutoWalkPreferences(preferences: AutoWalkPreferences) {
  try {
    localStorage.setItem(storageKey, JSON.stringify(preferences))
    return true
  } catch { return false }
}

export function PetWalkSettings({ preferences, onChange, saveFailed, onRetrySave }: {
  preferences: AutoWalkPreferences
  onChange: (preferences: AutoWalkPreferences) => void
  saveFailed: boolean
  onRetrySave: () => void
}) {
  const intervals = autoWalkFrequencies[preferences.frequency].gestures + 1
  const min = intervals * idleDelayMin / 60_000
  const max = intervals * idleDelayMax / 60_000

  return <section className="pet-feature pet-walk-settings" aria-labelledby="pet-walk-settings-title">
    <h2 id="pet-walk-settings-title">自动散步</h2>
    <label className="pet-walk-switch">
      <span>空闲时自动散步</span>
      <input type="checkbox" role="switch" checked={preferences.enabled}
        onChange={event => onChange({ ...preferences, enabled: event.target.checked })} />
    </label>
    <fieldset className="pet-walk-frequency" aria-describedby="pet-walk-frequency-hint">
      <legend>散步频率</legend>
      <div className="pet-walk-options">
        {choices.map(frequency => <label key={frequency}>
          <input type="radio" name="pet-walk-frequency" value={frequency} checked={preferences.frequency === frequency}
            onChange={() => onChange({ ...preferences, frequency })} />
          {autoWalkFrequencies[frequency].label}
        </label>)}
      </div>
    </fieldset>
    <p className="pet-feature-note" id="pet-walk-frequency-hint" role="status">开启后，空闲时约每 {min}～{max} 分钟走一趟。</p>
    <fieldset className="pet-walk-frequency">
      <legend>活动范围</legend>
      <div className="pet-walk-options">
        <label><input type="radio" name="pet-walk-range" value="near" checked={preferences.range === 'near'}
          onChange={() => onChange({ ...preferences, range: 'near' })} />附近走走</label>
        <label><input type="radio" name="pet-walk-range" value="roam" checked={preferences.range === 'roam'}
          onChange={() => onChange({ ...preferences, range: 'roam' })} />爱逛一圈</label>
      </div>
    </fieldset>
    {preferences.range === 'roam' && <p className="pet-feature-note">走得远一点，途中停下张望。按住拖动可以换个出发点。</p>}
    {saveFailed && <div>
      <p role="alert">本次设置已生效，暂未保存到本机。</p>
      <button type="button" className="pet-retry" onClick={onRetrySave}>重试保存</button>
    </div>}
  </section>
}
