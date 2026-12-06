<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Segmented, Switch } from '@goobkit/ui'
  import { System } from '@wailsio/runtime'
  import Toggle from '../parts/Toggle.svelte'
  import { settings, setSetting } from '../lib/settings.svelte.js'
  const mac = System.IsMac()
  const shrink = [
    { value: 'off', label: 'As they are' },
    { value: 'lossless', label: 'Smaller, lossless' },
    { value: 'lossy', label: 'Much smaller' },
  ]
  const routes = [
    { value: 'auto', label: 'Best way' },
    { value: 'wifi', label: 'Wi-Fi' },
    { value: 'bluetooth', label: 'Bluetooth' },
  ]
</script>

<SettingsPane title="Files">
  <SettingsGroup footer="Files from the phone go to Downloads.">
    <Toggle key="receiveFiles" title="Take files sent from the phone" />
    {#if mac}
      <Toggle key="sendToPhone" title="Send to Phone from other apps"
        description="In the Services menu and on right-click › Services: files go to the phone; a link opens there; other text lands on its clipboard." />
    {/if}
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

  <SettingsGroup title="Pictures"
    footer="For PNG pictures sent to the phone, copied ones included. Lossless repacks them without changing a pixel (a screenshot often comes out a third smaller); much smaller makes them a high-quality JPEG, around a tenth of the size, unless they have transparency.">
    <SettingsRow title="PNG pictures, before sending">
      <Segmented value={settings.imageShrink} options={shrink} label="PNG pictures, before sending" onchange={(v) => setSetting('imageShrink', v)} />
    </SettingsRow>
  </SettingsGroup>

  <SettingsGroup title="While they cross">
    <Toggle key="transferPanel" title="Show progress in the menu bar panel" />
    <Toggle key="transferNotif" title="A notification when a file has been sent" />
  </SettingsGroup>
</SettingsPane>
