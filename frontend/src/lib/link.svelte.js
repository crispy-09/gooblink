// What the core shows (internal/core Snapshot), kept up to date from Go's "link:changed" pushes, shared by the main
// window and the panel. Actions go straight to the bound Link service.
import { Events } from '@wailsio/runtime'
import { Link } from '../../bindings/gooblink/index.js'

export const view = $state({ link: { phase: 'off' }, notifs: [], sources: [], battery: -1, paired: false })

export async function loadLink() {
  Object.assign(view, await Link.Snapshot())
  Events.On('link:changed', (e) => Object.assign(view, e.data))
}

export { Link }

// The phase in words, for the panel's status line and the Pairing pane.
export function phaseText(v) {
  switch (v.link?.phase) {
    case 'ready': return 'Connected'
    case 'searching': return 'Looking for the phone…'
    case 'connecting': return 'Connecting…'
    case 'pairing': return 'Pairing…'
    case 'needsRepair': return 'Needs pairing again'
    case 'unpaired': return 'Not paired'
    case 'off': return v.link?.reason || 'Bluetooth is off'
    case 'held': return 'Paused while the older GoobLink runs'
    default: return ''
  }
}

// Where a position is now, from when it was reported (the core sends position and its time).
export function positionNow(m, now = Date.now()) {
  if (!m) return 0
  let p = m.position
  if (m.playing) p += ((now - Date.parse(m.at)) / 1000) * (m.rate > 0 ? m.rate : 1)
  return m.duration > 0 ? Math.min(p, m.duration) : p
}

export function clock(s) {
  s = Math.max(0, Math.floor(s))
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}

export function ago(ms, now = Date.now()) {
  const m = Math.round((now - ms) / 60000)
  if (m < 1) return 'now'
  if (m < 60) return `${m} min`
  const h = Math.round(m / 60)
  if (h < 24) return `${h} h`
  return `${Math.round(h / 24)} d`
}
