<!--
  The phone's notifications: newest first, with the app's icon, its buttons, a reply field where the app takes
  replies, and dismiss (which removes it on the phone too).
-->
<script>
  import { IconButton, TextField } from '@goobkit/ui'
  import X from '@lucide/svelte/icons/x'
  import Reply from '@lucide/svelte/icons/reply'
  import ExternalLink from '@lucide/svelte/icons/external-link'
  import Bell from '@lucide/svelte/icons/bell'
  import { view, Link, ago } from '../lib/link.svelte.js'
  import { settings } from '../lib/settings.svelte.js'

  let replying = $state('')
  let text = $state('')
  // A reply that couldn't go (the phone out of reach) stays in the field and on the notification as a draft.
  async function send(key) {
    if (!text.trim()) return
    if (await Link.Reply(key, text)) { replying = ''; text = '' }
  }
  function toggle(n) {
    replying = replying === n.key ? '' : n.key
    text = n.draft ?? ''
  }
  const list = $derived([...(view.notifs ?? [])].sort((a, b) => b.time - a.time))
</script>

{#if !settings.mirrorNotifs}
  <p class="none">Notifications from the phone are switched off.</p>
{:else if !list.length}
  <p class="none"><Bell size={16} strokeWidth={2} aria-hidden="true" /> No notifications</p>
{:else}
  <ul>
    {#each list as n (n.key)}
      <li>
        {#if n.icon}<img class="icon" src={n.icon} alt="" />{:else}<span class="icon blank"></span>{/if}
        <div class="body">
          <div class="top"><span class="app">{n.app}</span><span class="when">{ago(n.time)}</span></div>
          {#if n.title}<span class="title">{n.title}</span>{/if}
          {#if n.text}<span class="text">{n.text}</span>{/if}
          {#if n.live && n.progress >= 0}<progress max="100" value={n.progress}></progress>{/if}
          {#if n.actions?.length || n.canReply}
            <div class="acts">
              {#each n.actions as a}<button class="act" onclick={() => Link.Act(n.key, a.i)}>{a.title}</button>{/each}
            </div>
          {/if}
          {#if n.draft && replying !== n.key}
            <button class="draft" onclick={() => toggle(n)}>Not sent: {n.draft}</button>
          {/if}
          {#if replying === n.key}
            <form class="reply" onsubmit={(e) => { e.preventDefault(); send(n.key) }}>
              <TextField bind:value={text} placeholder="Reply" />
            </form>
          {/if}
        </div>
        <div class="side">
          {#if !n.call}<IconButton icon={X} size="sm" label="Dismiss on the phone" onclick={() => Link.Dismiss(n.key)} />{/if}
          {#if n.canReply}<IconButton icon={Reply} size="sm" label="Reply" onclick={() => toggle(n)} />{/if}
          {#if settings.clickOpensOnPhone}<IconButton icon={ExternalLink} size="sm" label="Open on the phone" onclick={() => Link.OpenOnPhone(n.key)} />{/if}
        </div>
      </li>
    {/each}
  </ul>
{/if}

<style>
  /* One box, as the settings groups are: --group (inside the window's card, the frame's colour; the panel sets its
     own) with a thin outline, rows divided by hairlines. */
  ul {
    list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column;
    background: var(--group); border: var(--box-border, 0.5px solid var(--separator)); border-radius: var(--radius-lg); overflow: hidden;
  }
  li { display: flex; gap: var(--space-3); padding: var(--space-3) var(--space-3) var(--space-3) var(--space-4); }
  li + li { border-top: 0.5px solid var(--separator); }
  li:hover { background: var(--hover); }
  .icon { width: 24px; height: 24px; border-radius: var(--radius-xs); flex: none; margin-top: 2px; }
  .blank { background: var(--fill); }
  .body { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 1px; }
  .top { display: flex; gap: var(--space-2); color: var(--text-2); font-size: var(--text-xs); }
  .app { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .when { flex: none; }
  .title { font-weight: var(--weight-medium); }
  .text { color: var(--text-2); font-size: var(--text-sm); overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
  .acts { display: flex; flex-wrap: wrap; gap: var(--space-2); margin-top: var(--space-2); }
  .act { font: inherit; font-size: var(--text-sm); color: var(--accent-text); background: var(--fill); border: none; border-radius: var(--radius-full); padding: 2px var(--space-3); cursor: pointer; }
  .act:hover { background: var(--pressed); }
  .draft { font: inherit; font-size: var(--text-sm); text-align: start; color: var(--text-2); background: none; border: none; padding: 0; margin-top: var(--space-1); cursor: pointer; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .draft:hover { color: var(--text); }
  .reply { margin-top: var(--space-2); }
  .side { display: flex; flex-direction: column; gap: 2px; flex: none; }
  .none { display: flex; align-items: center; justify-content: center; gap: var(--space-2); color: var(--text-2); margin: var(--space-6) 0; }
  progress { width: 100%; height: 4px; accent-color: var(--accent); }
</style>
