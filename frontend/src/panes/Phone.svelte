<!-- The phone: its state, the quick actions with their names, what plays, and its notifications. -->
<script>
  import { Button, Notice, ProgressBar } from '@goobkit/ui'
  import { Events } from '@wailsio/runtime'
  import BellRing from '@lucide/svelte/icons/bell-ring'
  import Moon from '@lucide/svelte/icons/moon'
  import Lock from '@lucide/svelte/icons/lock'
  import Upload from '@lucide/svelte/icons/upload'
  import Camera from '@lucide/svelte/icons/camera'
  import { view, Link, phaseText } from '../lib/link.svelte.js'
  import { settings } from '../lib/settings.svelte.js'
  import Battery from '../parts/Battery.svelte'
  import NowPlaying from '../parts/NowPlaying.svelte'
  import NotificationList from '../parts/Notifications.svelte'

  const ready = $derived(view.link?.phase === 'ready')
</script>

<div class="phone gk-scroll" data-file-drop-target>
  <div class="inner">
    <header>
      <h1>{view.phoneName || 'Phone'}</h1>
      <p class="status">
        {#if view.notice}<span role="status">{view.notice}</span>{:else}
          {phaseText(view)}
          {#if ready && view.battery >= 0} · <Battery level={view.battery} charging={view.charging} />{/if}
          {#if ready && view.signal != null} · signal {view.signal} dBm{/if}
          {#if ready && view.dnd} · Do Not Disturb{/if}
        {/if}
      </p>
    </header>

    {#if !view.paired}
      <Notice action="Pair" onaction={() => Events.Emit('navigate', 'pairing')}>No phone is paired yet.</Notice>
    {:else}
      {#if ready && !view.listenerOK}
        <Notice tone="warning">The phone doesn't let GoobLink read its notifications. Allow it in the phone's settings.</Notice>
      {/if}
      <div class="actions">
        <Button pill icon={BellRing} disabled={!ready} onclick={() => Link.Ring(!view.ringing)}>{view.ringing ? 'Stop ringing' : 'Ring'}</Button>
        <Button pill icon={Moon} disabled={!ready} onclick={() => Link.SetPhoneDND(!view.dnd)}>{view.dnd ? 'Do Not Disturb off' : 'Do Not Disturb'}</Button>
        <Button pill icon={Lock} disabled={!ready} onclick={() => Link.LockPhone()}>Lock</Button>
        <Button pill icon={Upload} disabled={!ready} onclick={() => Link.ChooseAndSend()}>Send files</Button>
        <Button pill icon={Camera} disabled={!ready} onclick={() => Link.ScreenshotPhone()}>Screenshot</Button>
      </div>
      {#if view.transfer}
        <ProgressBar value={view.transfer.fraction} label={(view.transfer.sending ? 'Sending ' : 'Receiving ') + view.transfer.name}
          detail={view.transfer.secondsLeft >= 0 ? `${view.transfer.secondsLeft} s left` : ''} />
      {/if}
      <h2>Playing</h2>
      {#if view.phoneMedia || view.computerMedia}<NowPlaying />{:else}<p class="dim">Nothing is playing.</p>{/if}
      <h2>Notifications</h2>
      <NotificationList />
    {/if}
  </div>
</div>

<style>
  /* Scrolls inside the window's card; the content keeps a readable width in a wide window, as the settings do. */
  .phone { height: 100%; overflow: auto; }
  .inner { max-width: 760px; margin: 0 auto; padding: var(--space-6) var(--space-7) var(--space-8); display: flex; flex-direction: column; gap: var(--space-4); }
  h1 { margin: 0; font-size: var(--text-2xl); font-weight: var(--weight-semibold); }
  h2 { margin: var(--space-3) 0 0; font-size: var(--text-md); font-weight: var(--weight-semibold); }
  .status { margin: var(--space-1) 0 0; color: var(--text-2); display: flex; align-items: center; gap: var(--space-1); min-height: 20px; }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .notice, .dim { margin: 0; color: var(--text-2); }
  .phone :global(.playing) { padding: 0; }
</style>
