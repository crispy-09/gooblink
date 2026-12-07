import '@goobkit/ui/tokens.css'
import '@goobkit/ui/base.css'
import { mount } from 'svelte'
import { Events, System } from '@wailsio/runtime'
import { followSuiteTheme } from '@goobkit/ui'
import { Service as SuiteTheme } from '../bindings/goobkit/theme/index.js'
import { loadSettings } from './lib/settings.svelte.js'
import { loadLink } from './lib/link.svelte.js'
import App from './App.svelte'
import Panel from './Panel.svelte'

// One page, two surfaces: the main window loads "/", the macOS menu bar panel loads "/#panel".
const isPanel = location.hash === '#panel'
const root = document.documentElement
root.dataset.surface = isPanel ? 'panel' : 'window'
// On macOS the main window's title bar is hidden and the traffic lights sit over the sidebar.
// System.IsMac() can still be unset this early in a packaged build (the sidebar then slid under the traffic lights),
// so the web view's own user agent decides too.
const mac = System.IsMac() || /Macintosh/.test(navigator.userAgent)
if (mac && !isPanel) root.dataset.titlebar = 'inset'

// The suite theme (GoobKit's contracts/theme.md): light or dark and the colour, shared by every Goob app. The accent
// is this app's own (GoobLink's is teal), for the "each app's own" choice and when no colour is found.
await followSuiteTheme({
  accent: 'teal',
  get: () => SuiteTheme.Get(),
  set: (change) => SuiteTheme.Set(change),
  subscribe: (fn) => Events.On('goob:theme', (e) => fn(e.data)),
})
await loadSettings().catch(() => {})
await loadLink().catch(() => {})

mount(isPanel ? Panel : App, { target: document.getElementById('app') })
