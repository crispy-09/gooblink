// node --test (npm test): the same cases as internal/files/words_test.go and the phone's WordsTest.kt.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { bytes, timeLeft, transferText } from './transfer.js'

test('time left', () => {
  const cases = [
    [-1, ''], [0, 'a few seconds left'], [9, 'a few seconds left'], [10, 'about 10 s left'], [12, 'about 10 s left'],
    [13, 'about 15 s left'], [47, 'about 45 s left'], [57, 'about 55 s left'], [58, 'about 1 min left'],
    [89, 'about 1 min left'], [90, 'about 2 min left'], [200, 'about 3 min left'], [3569, 'about 59 min left'],
    [3570, 'about 1 h left'], [4800, 'about 1 h 20 min left'], [7200, 'about 2 h left'], [36000, 'about 10 h left'],
  ]
  for (const [s, want] of cases) assert.equal(timeLeft(s), want, `timeLeft(${s})`)
})

test('bytes', () => {
  assert.equal(bytes(0), '0 bytes')
  assert.equal(bytes(512 * 1024), '512 KB')
  assert.equal(bytes(3 * 2 ** 20), '3 MB')
  assert.equal(bytes(120 * 2 ** 20), '120 MB')
  assert.equal(bytes(1434 * 2 ** 20), '1.4 GB')
})

test('transfer text', () => {
  const mb = 2 ** 20
  const cases = [
    [{ name: 'photo.jpg', sending: true, secondsLeft: -1, bytes: 0, total: 3 * mb, count: 1, index: 1 }, false,
      'Sending photo.jpg', '0 bytes of 3 MB'],
    [{ name: 'photo.jpg', sending: true, secondsLeft: -1, total: 3 * mb, count: 1, index: 1 }, true, 'Sending photo.jpg', ''],
    [{ name: 'film.mov', secondsLeft: 200, bytes: 120 * mb, total: 1434 * mb, count: 1, index: 1 }, false,
      'Receiving film.mov', '120 MB of 1.4 GB · about 3 min left'],
    [{ name: 'film.mov', secondsLeft: 200, bytes: 120 * mb, total: 1434 * mb, count: 1, index: 1 }, true,
      'Receiving film.mov', 'about 3 min left'],
    [{ name: 'b.png', sending: true, secondsLeft: 25, bytes: 512 * 1024, total: 2 * mb, count: 5, index: 2 }, false,
      'Sending b.png (2 of 5)', '512 KB of 2 MB · about 25 s left'],
    [{ name: 'x', secondsLeft: 4, count: 0 }, false, 'Receiving x', 'a few seconds left'],
  ]
  for (const [t, short, label, detail] of cases) assert.deepEqual(transferText(t, short), { label, detail })
})
