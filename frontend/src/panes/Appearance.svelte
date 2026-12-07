<!-- The suite's Appearance settings (GoobKit), and whether the phone app takes the same colour. -->
<script>
  import { SettingsPane, SettingsGroup, AppearancePane } from '@goobkit/ui'
  import Toggle from '../parts/Toggle.svelte'
</script>

<SettingsPane title="Appearance">
  <AppearancePane embedded />

  <SettingsGroup title="The phone"
    footer="The phone app takes the colour and background tint from here and keeps its own light or dark setting. With “Each app's own”, it keeps its own colour too.">
    <Toggle key="phoneTheme" title="Phone app uses these colours" />
  </SettingsGroup>
</SettingsPane>
