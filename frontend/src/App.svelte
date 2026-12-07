<!-- The main window: the phone, then the settings panes. -->
<script>
  import { AppWindow, Sidebar, SidebarItem, Toaster } from '@goobkit/ui'
  import { Events, System } from '@wailsio/runtime'
  import Smartphone from '@lucide/svelte/icons/smartphone'
  import Settings from '@lucide/svelte/icons/settings'
  import Bell from '@lucide/svelte/icons/bell'
  import AudioLines from '@lucide/svelte/icons/audio-lines'
  import Clipboard from '@lucide/svelte/icons/clipboard'
  import Moon from '@lucide/svelte/icons/moon'
  import Lock from '@lucide/svelte/icons/lock'
  import Folder from '@lucide/svelte/icons/folder'
  import Bluetooth from '@lucide/svelte/icons/bluetooth'
  import Paintbrush from '@lucide/svelte/icons/paintbrush'
  import Phone from './panes/Phone.svelte'
  import General from './panes/General.svelte'
  import Notifications from './panes/Notifications.svelte'
  import Media from './panes/Media.svelte'
  import ClipboardPane from './panes/Clipboard.svelte'
  import Focus from './panes/Focus.svelte'
  import Continuity from './panes/Continuity.svelte'
  import Files from './panes/Files.svelte'
  import Pairing from './panes/Pairing.svelte'
  import Screen from './panes/Screen.svelte'
  import Appearance from './panes/Appearance.svelte'
  import MonitorSmartphone from '@lucide/svelte/icons/monitor-smartphone'
  import { view } from './lib/link.svelte.js'

  const panes = [
    { id: 'phone', label: 'Phone', icon: Smartphone, tint: 'teal', component: Phone },
    { id: 'general', label: 'General', icon: Settings, tint: 'gray', component: General, settings: true },
    { id: 'notifications', label: 'Notifications', icon: Bell, tint: 'red', component: Notifications, settings: true },
    { id: 'media', label: 'Media', icon: AudioLines, tint: 'pink', component: Media, settings: true },
    { id: 'clipboard', label: 'Clipboard', icon: Clipboard, tint: 'orange', component: ClipboardPane, settings: true },
    { id: 'focus', label: 'Focus', icon: Moon, tint: 'indigo', component: Focus, settings: true },
    { id: 'continuity', label: 'Continuity', icon: Lock, tint: 'blue', component: Continuity, settings: true },
    { id: 'files', label: 'Files', icon: Folder, tint: 'green', component: Files, settings: true },
    ...(System.IsMac() ? [{ id: 'screen', label: 'Screen', icon: MonitorSmartphone, tint: 'teal', component: Screen, settings: true }] : []),
    { id: 'pairing', label: 'Pairing', icon: Bluetooth, tint: 'blue', component: Pairing, settings: true },
    { id: 'appearance', label: 'Appearance', icon: Paintbrush, tint: 'purple', component: Appearance, settings: true },
  ]
  let current = $state(view.paired ? 'phone' : 'pairing')
  const pane = $derived(panes.find((p) => p.id === current) ?? panes[0])

  Events.On('navigate', (e) => { if (panes.some((p) => p.id === e.data)) current = e.data })

  function keys(e) {
    if ((System.IsMac() ? e.metaKey : e.ctrlKey) && e.key === ',') {
      e.preventDefault()
      current = 'general'
    }
  }
</script>

<svelte:window onkeydown={keys} />

<AppWindow>
  {#snippet sidebar()}
    <Sidebar>
      {#each panes.filter((p) => !p.settings) as p}
        <SidebarItem icon={p.icon} label={p.label} tint={p.tint} selected={current === p.id} onclick={() => (current = p.id)} />
      {/each}
      <p class="gk-sidebar-heading">Settings</p>
      {#each panes.filter((p) => p.settings) as p}
        <SidebarItem icon={p.icon} label={p.label} tint={p.tint} selected={current === p.id} onclick={() => (current = p.id)} />
      {/each}
    </Sidebar>
  {/snippet}
  <pane.component />
</AppWindow>
<Toaster />

<style>
  /* The window never scrolls as a whole (only its panes do): a pop-up list placed below the fold once scrolled the
     whole page, sidebar and traffic lights included. */
  :global(html[data-surface='window']), :global(html[data-surface='window'] body) { overflow: hidden; height: 100%; }
</style>
