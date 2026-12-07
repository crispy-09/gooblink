// A transfer in words, the same on every surface: internal/files/words.go (the Touch Bar's toasts, --status) and
// the phone's notification (android … Words.kt) say it the same way; each has a test with the same cases.

// "512 KB", "3.2 MB", "1.4 GB" (as files.Bytes).
export function bytes(n) {
  const one = (f, unit) => `${f.toFixed(1).replace(/\.0$/, '')} ${unit}`
  if (n >= 2 ** 30) return one(n / 2 ** 30, 'GB')
  if (n >= 2 ** 20) return one(n / 2 ** 20, 'MB')
  if (n >= 2 ** 10) return `${Math.floor(n / 2 ** 10)} KB`
  return `${n} bytes`
}

// How long is left, the way a person reads it: '' with no estimate yet (< 0), "a few seconds left" under 10 s,
// "about 25 s left" (to 5 s) under a minute, "about 3 min left", then "about 1 h 20 min left".
export function timeLeft(seconds) {
  if (seconds == null || seconds < 0) return ''
  if (seconds < 10) return 'a few seconds left'
  const s = Math.round(seconds / 5) * 5
  if (s < 60) return `about ${s} s left`
  const m = Math.round(seconds / 60)
  if (m < 60) return `about ${Math.max(m, 1)} min left`
  return m % 60 === 0 ? `about ${m / 60} h left` : `about ${Math.floor(m / 60)} h ${m % 60} min left`
}

// The label ("Sending photo.jpg", "Receiving clip.mov (2 of 5)") and the detail ("120 MB of 1.4 GB · about 3 min
// left") of a transfer as the core reports it (files.Progress). short leaves the sizes out (the menu bar panel).
export function transferText(t, short = false) {
  let label = `${t.sending ? 'Sending' : 'Receiving'} ${t.name}`
  if (t.count > 1) label += ` (${Math.max(1, t.index)} of ${t.count})`
  const parts = []
  if (!short && t.total > 0) parts.push(`${bytes(t.bytes)} of ${bytes(t.total)}`)
  const left = timeLeft(t.secondsLeft)
  if (left) parts.push(left)
  return { label, detail: parts.join(' · ') }
}
