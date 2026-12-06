<!-- The name of a macOS shortcut (Shortcuts app) to run at some moment; empty runs none. -->
<script>
  import { untrack } from 'svelte'
  import { SettingsRow, TextField } from '@goobkit/ui'
  import { settings, setSetting } from '../lib/settings.svelte.js'
  let { key, title } = $props()
  let value = $state(untrack(() => settings[key]) ?? '')
</script>

<SettingsRow {title}>
  <TextField bind:value placeholder="Shortcut name" onchange={() => setSetting(key, value.trim())} />
</SettingsRow>
