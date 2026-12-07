<!--
  The menu bar panel (macOS): the phone at a glance. Its name, battery and signal; a row of round buttons (each one
  can be hidden in Settings › General); what plays on either side; the phone's notifications. Created hidden at
  start and kept loaded, so it opens at once; Escape closes an open menu first, then the panel.
-->
<script>
  import { IconButton, Button, ProgressBar, onEscape } from '@goobkit/ui'
  import { Events, Window, System } from '@wailsio/runtime'
  import Wifi from '@lucide/svelte/icons/wifi'
  import Video from '@lucide/svelte/icons/video'
  import BellRing from '@lucide/svelte/icons/bell-ring'
  import Moon from '@lucide/svelte/icons/moon'
  import Lock from '@lucide/svelte/icons/lock'
  import Upload from '@lucide/svelte/icons/upload'
  import Camera from '@lucide/svelte/icons/camera'
  import Settings from '@lucide/svelte/icons/settings'
  import Power from '@lucide/svelte/icons/power'
  import Smartphone from '@lucide/svelte/icons/smartphone'
  import { view, Link, phaseText } from './lib/link.svelte.js'
  import { settings } from './lib/settings.svelte.js'
  import Battery from './parts/Battery.svelte'
  import NowPlaying from './parts/NowPlaying.svelte'
  import Notifications from './parts/Notifications.svelte'

  const open = (pane) => Events.Emit('panel:open-main', pane)
  const ready = $derived(view.link?.phase === 'ready')
  const mac = System.IsMac()
  let canMirror = $state(false)
  Link.CanMirror().then((v) => (canMirror = v))
  onEscape(() => Window.Hide())
</script>

<div class="panel">
  <header>
    <span class="phone"><Smartphone size={16} strokeWidth={2} aria-hidden="true" /></span>
    <div class="who">
      <span class="name">{view.phoneName || 'Phone'}</span>
      <span class="status">
        {#if view.notice}<span class="say" role="status">{view.notice}</span>{:else}
          {phaseText(view)}
          {#if ready && view.battery >= 0}<Battery level={view.battery} charging={view.charging} />{/if}
        {/if}
      </span>
    </div>
    <IconButton icon={Settings} label="Settings" size="sm" onclick={() => open('general')} />
    <IconButton icon={Power} label="Quit GoobLink" size="sm" onclick={() => Events.Emit('app:quit')} />
  </header>

  {#if !view.paired}
    <div class="empty">
      <p>No phone is paired yet.</p>
      <Button variant="primary" onclick={() => open('pairing')}>Pair a phone</Button>
    </div>
  {:else}
    <div class="actions">
      {#if settings.menuRing}
        <IconButton icon={BellRing} variant="outlined" label={view.ringing ? 'Stop ringing' : 'Ring the phone'} pressed={view.ringing} disabled={!ready} onclick={() => Link.Ring(!view.ringing)} />
      {/if}
      {#if settings.menuDND}
        <IconButton icon={Moon} variant="outlined" label={view.dnd ? 'Turn off Do Not Disturb on the phone' : 'Turn on Do Not Disturb on the phone'} pressed={view.dnd} disabled={!ready} onclick={() => Link.SetPhoneDND(!view.dnd)} />
      {/if}
      {#if settings.menuLock}
        <IconButton icon={Lock} variant="outlined" label="Lock the phone" disabled={!ready} onclick={() => Link.LockPhone()} />
      {/if}
      {#if settings.menuFiles}
        <IconButton icon={Upload} variant="outlined" label="Send files to the phone" disabled={!ready} onclick={() => Link.ChooseAndSend()} />
      {/if}
      {#if settings.mirror && settings.menuScreen && canMirror}
        <IconButton icon={Smartphone} variant="outlined" label="Show the phone's screen" onclick={() => Link.ShowPhone('screen', '', '')} />
      {/if}
      {#if settings.mirror && settings.menuCamera && canMirror}
        <IconButton icon={Video} variant="outlined" label="Show the phone's camera" onclick={() => Link.ShowPhone('camera', '', '')} />
      {/if}
      {#if settings.menuHotspot && mac}
        <IconButton icon={Wifi} variant="outlined" label={view.hotspot ? "Leave the phone's hotspot" : "Join the phone's hotspot"} pressed={view.hotspot} disabled={!ready} onclick={() => Link.SetHotspot(!view.hotspot)} />
      {/if}
      {#if settings.menuScreenshot}
        <IconButton icon={Camera} variant="outlined" label="Screenshot of the phone to the clipboard" disabled={!ready} onclick={() => Link.ScreenshotPhone()} />
      {/if}
    </div>

    {#if view.link?.phase === 'held'}
      <p class="notice" role="status">{view.link.reason}</p>
    {/if}
    {#if view.transfer && settings.transferPanel}
      <div class="transfer">
        <ProgressBar value={view.transfer.fraction} label={(view.transfer.sending ? 'Sending ' : 'Receiving ') + view.transfer.name}
          detail={view.transfer.secondsLeft >= 0 ? `${view.transfer.secondsLeft} s left` : ''} />
      </div>
    {/if}

    {#if settings.menuMusic}<NowPlaying compact />{/if}
    <div class="list gk-scroll"><Notifications /></div>
  {/if}
</div>

<style>
  :global(html[data-surface='panel']), :global(html[data-surface='panel'] body) { background: transparent; }
  /* GoobKit's menu bar panel: the window is transparent with native 12 pt corners and shadow; the page paints the
     frame's colour with the card's thin outline along those corners. Its boxes (the music card, the notifications)
     are small cards on the frame: the card's colour and outline. */
  .panel {
    height: 100vh; display: flex; flex-direction: column; background: var(--frame);
    border-radius: 12px; box-shadow: inset 0 0 0 1px var(--card-border);
    --group: var(--card); --box-border: 1px solid var(--card-border);
  }
  header { display: flex; align-items: center; gap: var(--space-2); padding: var(--space-4) var(--space-4) var(--space-3) var(--space-5); }
  .phone { display: grid; place-items: center; width: 30px; height: 30px; border-radius: 50%; background: var(--fill); color: var(--accent); flex: none; }
  .who { flex: 1; min-width: 0; display: flex; flex-direction: column; }
  .name { font-weight: var(--weight-semibold); font-size: var(--text-lg); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .status { display: flex; align-items: center; gap: var(--space-2); color: var(--text-2); font-size: var(--text-sm); min-height: 18px; min-width: 0; }
  .say { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .actions { display: flex; justify-content: center; gap: var(--space-2); padding: var(--space-1) var(--space-4) var(--space-4); }
  .notice { margin: 0 var(--space-5) var(--space-3); font-size: var(--text-sm); color: var(--text-2); }
  .transfer { padding: 0 var(--space-5) var(--space-3); }
  .list { flex: 1; min-height: 0; padding: 0 var(--space-4) var(--space-4); }
  .empty { flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: var(--space-4); color: var(--text-2); }
</style>
