<!-- One setting with a switch: every feature has one. -->
<script>
  import { SettingsRow, Switch } from '@goobkit/ui'
  import { settings, setSetting } from '../lib/settings.svelte.js'
  let { key, title, description = '', disabled = false } = $props()
</script>

<SettingsRow {title} {description}>
  <Switch checked={settings[key]} {disabled} onchange={(on) => setSetting(key, on)} />
</SettingsRow>
