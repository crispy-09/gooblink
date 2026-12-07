<!--
  What plays on the phone and on this computer, with their buttons, and the hand-over between them. The computer's
  side comes from media sources (GoobMusic and others); the phone's from its own player.
-->
<script>
  import { IconButton, Menu } from '@goobkit/ui'
  import ChevronDown from '@lucide/svelte/icons/chevron-down'
  import MonitorDown from '@lucide/svelte/icons/monitor-down'
  import Play from '@lucide/svelte/icons/play'
  import Pause from '@lucide/svelte/icons/pause'
  import SkipBack from '@lucide/svelte/icons/skip-back'
  import SkipForward from '@lucide/svelte/icons/skip-forward'
  import Smartphone from '@lucide/svelte/icons/smartphone'
  import Monitor from '@lucide/svelte/icons/monitor'
  import { view, Link, positionNow, clock } from '../lib/link.svelte.js'
  import { settings } from '../lib/settings.svelte.js'

  let { compact = false } = $props()
  let now = $state(Date.now())
  $effect(() => {
    const t = setInterval(() => (now = Date.now()), 1000)
    return () => clearInterval(t)
  })
  const ready = $derived(view.link?.phase === 'ready')
  const phone = $derived(ready && settings.showPhoneMedia ? view.phoneMedia : null)
  const here = $derived(view.computerMedia)
  // The menu bar panel shows one card: the device that plays (the phone's when both or neither do). Its hand-over
  // button says where the music would go; with both playing, the card offers both ways.
  const hereOnly = $derived(compact && phone && here && here.playing && !phone.playing)
  const showPhone = $derived(phone && !hereOnly)
  const showHere = $derived(here && (!compact || !phone || hereOnly))
  const both = $derived(compact && phone && here && phone.playing && here.playing && settings.handoff)
  // The phone gone while it played: offered to carry on here.
  const left = $derived(!ready && settings.handoff && settings.offerLeftBehind ? view.leftBehind : null)

  // The phone's players, when it has more than one: choosing one makes it the one shown and controlled.
  let playersOpen = $state(false)
  let playersAnchor = $state(null)
  const players = $derived((phone?.sessions ?? []).map((s) => ({
    label: s.app + (s.playing ? ' (playing)' : ''),
    checked: s.pkg === (phone.sel || phone.pkg),
    onSelect: () => Link.PhoneCommand('select', 0, s.pkg),
  })))
  function choosePlayer(e) {
    playersAnchor = e.currentTarget.getBoundingClientRect()
    playersOpen = true
  }
</script>

{#snippet card(m, side, art)}
  <div class="card" class:compact>
    {#if art}<img class="art" src={art} alt="" />{:else}<div class="art blank">{#if side === 'phone'}<Smartphone size={18} strokeWidth={2} aria-hidden="true" />{:else}<Monitor size={18} strokeWidth={2} aria-hidden="true" />{/if}</div>{/if}
    <div class="text">
      <span class="title">{m.title}</span>
      {#if side === 'phone' && players.length > 1}
        <button class="sub player" onclick={choosePlayer} aria-haspopup="menu">
          {[m.artist, m.app].filter(Boolean).join(' · ')}<ChevronDown size={12} strokeWidth={2} aria-hidden="true" />
        </button>
      {:else}
        <span class="sub">{[m.artist, m.app].filter(Boolean).join(' · ')}</span>
      {/if}
      {#if m.duration > 0}
        <span class="time">{clock(positionNow(m, now))} / {clock(m.duration)}</span>
      {/if}
    </div>
    <div class="buttons">
      {#if side === 'phone'}
        <IconButton icon={SkipBack} size="sm" label="Previous" onclick={() => Link.PhoneCommand('prev', 0, '')} />
        <IconButton icon={m.playing ? Pause : Play} size="sm" label={m.playing ? 'Pause' : 'Play'} onclick={() => Link.PhoneCommand(m.playing ? 'pause' : 'play', 0, '')} />
        <IconButton icon={SkipForward} size="sm" label="Next" onclick={() => Link.PhoneCommand('next', 0, '')} />
        {#if settings.handoff}<IconButton icon={MonitorDown} size="sm" label="Play on this computer" onclick={() => Link.MoveToComputer()} />{/if}
        {#if both}<IconButton icon={Smartphone} size="sm" label="Play this computer's music on the phone" onclick={() => Link.MoveToPhone()} />{/if}
      {:else}
        <IconButton icon={SkipBack} size="sm" label="Previous" onclick={() => Link.ComputerCommand('previous', 0)} />
        <IconButton icon={m.playing ? Pause : Play} size="sm" label={m.playing ? 'Pause' : 'Play'} onclick={() => Link.ComputerCommand(m.playing ? 'pause' : 'play', 0)} />
        <IconButton icon={SkipForward} size="sm" label="Next" onclick={() => Link.ComputerCommand('next', 0)} />
        {#if settings.handoff && ready}<IconButton icon={Smartphone} size="sm" label="Play on the phone" onclick={() => Link.MoveToPhone()} />{/if}
      {/if}
    </div>
  </div>
{/snippet}

{#if phone || here || left}
  <div class="playing">
    {#if showPhone}{@render card(phone, 'phone', phone.art)}{/if}
    {#if left}
      <div class="card" class:compact>
        {#if left.art}<img class="art" src={left.art} alt="" />{:else}<div class="art blank"><Smartphone size={18} strokeWidth={2} aria-hidden="true" /></div>{/if}
        <div class="text">
          <span class="sub">The phone was playing</span>
          <span class="title">{[left.title, left.artist].filter(Boolean).join(' · ')}</span>
        </div>
        <div class="buttons">
          <IconButton icon={MonitorDown} size="sm" label="Carry on here, from where the phone would be by now" onclick={() => Link.TakeLeftBehind()} />
        </div>
      </div>
    {/if}
    {#if showHere}{@render card(here, 'computer', here.art)}{/if}
  </div>
  <Menu bind:open={playersOpen} anchor={playersAnchor} items={players} label="The phone's players" />
{/if}

<style>
  .playing { display: flex; flex-direction: column; gap: var(--space-2); padding: 0 var(--space-4) var(--space-3); }
  .card {
    display: flex; align-items: center; gap: var(--space-3); padding: var(--space-3); border-radius: var(--radius-lg);
    background: var(--group); border: var(--box-border, 0.5px solid var(--separator));
  }
  .art { width: 44px; height: 44px; border-radius: var(--radius-sm); object-fit: cover; flex: none; }
  .blank { display: grid; place-items: center; background: var(--fill); color: var(--text-2); }
  .text { flex: 1; min-width: 0; display: flex; flex-direction: column; }
  .title { font-weight: var(--weight-medium); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .sub, .time { color: var(--text-2); font-size: var(--text-sm); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .player { font: inherit; font-size: var(--text-sm); text-align: start; background: none; border: none; padding: 0; cursor: pointer; display: inline-flex; align-items: center; gap: 2px; max-width: 100%; }
  .player:hover { color: var(--text); }
  .time { font-variant-numeric: tabular-nums; }
  .buttons { display: flex; align-items: center; gap: 2px; flex: none; }
  .compact .art { width: 36px; height: 36px; }
</style>
