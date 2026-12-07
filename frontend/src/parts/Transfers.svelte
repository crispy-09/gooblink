<!--
  The files crossing now, each with its bar, how much has crossed and how long is left (lib/transfer.js), and a
  Cancel button (the core cancels the whole batch and tells the phone). short: the panel's narrow row, no sizes.
-->
<script>
  import { IconButton, ProgressBar } from '@goobkit/ui'
  import X from '@lucide/svelte/icons/x'
  import { view, Link } from '../lib/link.svelte.js'
  import { transferText } from '../lib/transfer.js'

  let { short = false } = $props()
  const list = $derived(view.transfers ?? [])
</script>

{#each list as t (t.id)}
  {@const words = transferText(t, short)}
  <div class="row">
    <ProgressBar value={t.fraction} label={words.label} detail={words.detail} />
    <IconButton icon={X} size="sm" label={t.count > 1 ? 'Cancel these files' : t.sending ? 'Cancel sending' : 'Cancel receiving'}
      onclick={() => Link.CancelTransfer(t.id)} />
  </div>
{/each}

<style>
  .row { display: flex; align-items: flex-end; gap: var(--space-2); }
  .row > :global(.gk-progress) { flex: 1; }
</style>
