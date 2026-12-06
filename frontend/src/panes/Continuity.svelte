<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Stepper } from '@goobkit/ui'
  import { System } from '@wailsio/runtime'
  import Toggle from '../parts/Toggle.svelte'
  import Shortcut from '../parts/Shortcut.svelte'
  import { settings, setSetting } from '../lib/settings.svelte.js'
  import { view } from '../lib/link.svelte.js'
  const mac = System.IsMac()
</script>

<SettingsPane title="Continuity">
  <SettingsGroup title="Locking when the phone leaves"
    footer="Bluetooth reaches through walls, so the link can stay up after you walk away: with the signal check on, a weak signal counts as gone too.">
    <Toggle key="lockWhenAway" title="Lock this computer when the phone goes away" />
    <SettingsRow title="After">
      <Stepper value={settings.lockDelay} min={5} max={600} step={5} unit="s" disabled={!settings.lockWhenAway}
        onchange={(v) => setSetting('lockDelay', v)} />
    </SettingsRow>
    <Toggle key="lockBySignal" title="Also when the signal stays weak" disabled={!settings.lockWhenAway} />
    <SettingsRow title="Weak means below" description={view.signal != null ? `Now ${view.signal} dBm` : ''}>
      <Stepper value={settings.lockLevel} min={-100} max={-50} step={1} unit="dBm" disabled={!settings.lockWhenAway || !settings.lockBySignal}
        onchange={(v) => setSetting('lockLevel', v)} />
    </SettingsRow>
  </SettingsGroup>

  <SettingsGroup title="Locking together">
    <Toggle key="lockPhoneWithMac" title="Lock the phone when I lock this computer" />
    <Toggle key="phoneCanLockMac" title="Let the phone lock this computer" />
  </SettingsGroup>

  <SettingsGroup title="Pages">
    <Toggle key="openLinks" title="Open pages shared from the phone" description="Web addresses only." />
  </SettingsGroup>

  {#if mac}
    <SettingsGroup title="Arriving and leaving" footer="Leaving counts after the phone has been gone for a minute.">
      <Shortcut key="arriveShortcut" title="Run a shortcut when the phone comes back" />
      <Shortcut key="leaveShortcut" title="Run a shortcut when it leaves" />
    </SettingsGroup>
  {/if}
</SettingsPane>
