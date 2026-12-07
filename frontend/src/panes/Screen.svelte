<!-- The phone's screen, its camera or one of its apps in a window (scrcpy through adb), and how it looks without a cable. -->
<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Segmented, Button, Menu } from '@goobkit/ui'
  import Smartphone from '@lucide/svelte/icons/smartphone'
  import Video from '@lucide/svelte/icons/video'
  import AppWindow from '@lucide/svelte/icons/app-window'
  import Toggle from '../parts/Toggle.svelte'
  import { settings, setSetting } from '../lib/settings.svelte.js'
  import { view, Link } from '../lib/link.svelte.js'

  let can = $state(false)
  Link.CanMirror().then((v) => (can = v))
  const quality = [
    { value: 'sharp', label: 'Sharpness' },
    { value: 'balanced', label: 'Balanced' },
    { value: 'smooth', label: 'Smoothness' },
  ]
  let appsOpen = $state(false)
  let appsAnchor = $state(null)
  const apps = $derived((view.apps ?? []).map((a) => ({ label: a.name, onSelect: () => Link.ShowPhone('app', a.pkg, a.name) })))
  const off = $derived(!settings.mirror || !can)
</script>

<SettingsPane title="Screen">
  <SettingsGroup
    footer={'Shown in scrcpy' + (can ? '' : ' (not installed: brew install scrcpy)') + ', which reaches the phone through adb: a cable with USB debugging on, or Wireless debugging with the two on one network. Where neither works and the phone is rooted, a direct link is made for it (Files › Direct link) and held while the window is open. An app opened in a window runs on a display the phone makes up for it, so the phone\'s own screen stays as it is.'}>
    <Toggle key="mirror" title="Show the phone in a window" />
    <SettingsRow title="Without a cable, prefer" description="Sharpness: full size, may stutter. Smoothness: a smaller picture, more frames.">
      <Segmented value={settings.mirrorQuality} options={quality} label="Without a cable, prefer" disabled={!settings.mirror}
        onchange={(v) => setSetting('mirrorQuality', v)} />
    </SettingsRow>
    <SettingsRow title="Open">
      <div class="open">
        <Button icon={Smartphone} disabled={off} onclick={() => Link.ShowPhone('screen', '', '')}>Screen</Button>
        <Button icon={Video} disabled={off} onclick={() => Link.ShowPhone('camera', '', '')}>Camera</Button>
        <Button icon={AppWindow} disabled={off || !apps.length}
          onclick={(e) => { appsAnchor = e.currentTarget.getBoundingClientRect(); appsOpen = true }}>An app…</Button>
      </div>
    </SettingsRow>
  </SettingsGroup>
  <!-- A note on its own, not an empty group (which would draw an empty box: a stray line on the card). -->
  <p class="note">With debugging on, anything running on this computer can install apps on the phone, read its files and act as you on it. Turn it off in the phone's Developer options when you don't need it.</p>
</SettingsPane>
<Menu bind:open={appsOpen} anchor={appsAnchor} items={apps} label="The phone's apps" />

<style>
  .note { margin: 0 var(--space-5); font-size: var(--text-sm); color: var(--text-2); line-height: var(--leading-tight); }
  .open { display: flex; gap: var(--space-2); flex-wrap: wrap; justify-content: flex-end; }
</style>
