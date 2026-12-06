<!--
  Pairing: the phone and this computer each show a six-digit code; when they match, both confirm. The code comes
  from the keys both sides exchanged, so a third device in between would show a different one.
-->
<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Button, Notice, Dialog } from '@goobkit/ui'
  import { view, Link, phaseText } from '../lib/link.svelte.js'

  const phase = $derived(view.link?.phase)
  let confirmForget = $state(false)
</script>

<SettingsPane title="Pairing">
  <SettingsGroup>
    <SettingsRow title={view.paired ? view.phoneName || 'Phone' : 'No phone paired'} description={phaseText(view)}>
      {#if view.paired}
        <Button variant="danger" onclick={() => (confirmForget = true)}>Forget</Button>
      {:else if phase !== 'pairing'}
        <Button variant="primary" disabled={phase === 'off'} onclick={() => Link.BeginPairing()}>Pair a phone</Button>
      {/if}
    </SettingsRow>
  </SettingsGroup>

  {#if phase === 'pairing'}
    <SettingsGroup title="Pairing">
      {#if view.link.code}
        <div class="code" aria-label="Pairing code">{view.link.code.slice(0, 3)} {view.link.code.slice(3)}</div>
        <p class="hint">Check that the phone shows the same code, then confirm on both.</p>
        <div class="buttons">
          <Button onclick={() => Link.CancelPairing()}>Cancel</Button>
          <Button variant="primary" disabled={view.link.confirmed} onclick={() => Link.ConfirmPairing()}>
            {view.link.confirmed ? 'Waiting for the phone…' : 'The codes match'}
          </Button>
        </div>
      {:else}
        <p class="hint">{view.link.hint || 'Open GoobLink on the phone and tap Pair with a Mac.'}</p>
        <div class="buttons"><Button onclick={() => Link.CancelPairing()}>Cancel</Button></div>
      {/if}
    </SettingsGroup>
  {/if}

  {#if phase === 'needsRepair'}
    <Notice tone="warning" action="Pair again" onaction={() => Link.BeginPairing()}>
      The phone no longer recognises this computer's key (it was reset or paired elsewhere). Pair again.
    </Notice>
  {/if}
</SettingsPane>

<Dialog bind:open={confirmForget} title="Forget this phone?">
  <p>The two stop connecting until they are paired again.</p>
  {#snippet actions()}
    <Button onclick={() => (confirmForget = false)}>Cancel</Button>
    <Button variant="danger" onclick={() => { confirmForget = false; Link.Unpair() }}>Forget</Button>
  {/snippet}
</Dialog>

<style>
  .code { font-size: 40px; font-weight: var(--weight-semibold); letter-spacing: 0.08em; text-align: center; padding: var(--space-5) 0 var(--space-2); font-variant-numeric: tabular-nums; }
  .hint { color: var(--text-2); text-align: center; margin: 0 var(--space-4) var(--space-4); }
  .buttons { display: flex; justify-content: center; gap: var(--space-3); padding-bottom: var(--space-5); }
</style>
