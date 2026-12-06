<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Segmented, Switch } from '@goobkit/ui'
  import { System } from '@wailsio/runtime'
  import Toggle from '../parts/Toggle.svelte'
  import { settings, setSetting } from '../lib/settings.svelte.js'
  const mac = System.IsMac()
  const routes = [
    { value: 'auto', label: 'Best way' },
    { value: 'wifi', label: 'Wi-Fi' },
    { value: 'bluetooth', label: 'Bluetooth' },
  ]
</script>

<SettingsPane title="Files">
  <SettingsGroup footer="Files from the phone go to Downloads.">
    <Toggle key="receiveFiles" title="Take files sent from the phone" />
  </SettingsGroup>

  <SettingsGroup title="How files cross"
    footer="The best way is the Wi-Fi both are on; when they aren't on the same one, a direct link (below). Bluetooth needs nothing else but is slow: about 30 KB a second.">
    <SettingsRow title="Files go by">
      <Segmented value={settings.transferRoute} options={routes} label="Files go by" onchange={(v) => setSetting('transferRoute', v)} />
    </SettingsRow>
    <SettingsRow title="Pictures by Bluetooth" description="Copied pictures and photos up to 1.5 MB: no network needed.">
      <Switch checked={settings.imageRoute === 'bluetooth'} disabled={settings.transferRoute !== 'auto'}
        onchange={(on) => setSetting('imageRoute', on ? 'bluetooth' : 'wifi')} />
    </SettingsRow>
    {#if mac}
      <Toggle key="directLink" title="Direct link when not on the same Wi-Fi"
        description="A rooted phone starts a network of its own and this computer joins it while files cross, then goes back to its Wi-Fi."
        disabled={settings.transferRoute !== 'auto'} />
    {/if}
  </SettingsGroup>

  <SettingsGroup title="While they cross">
    <Toggle key="transferPanel" title="Show progress in the menu bar panel" />
    <Toggle key="transferNotif" title="A notification when a file has been sent" />
  </SettingsGroup>
</SettingsPane>
