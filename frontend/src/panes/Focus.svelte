<script>
  import { SettingsPane, SettingsGroup } from '@goobkit/ui'
  import { System } from '@wailsio/runtime'
  import Toggle from '../parts/Toggle.svelte'
  import Shortcut from '../parts/Shortcut.svelte'
  const mac = System.IsMac()
</script>

<SettingsPane title="Focus">
  <SettingsGroup footer="While someone is at this computer (it isn't locked and has been used in the last five minutes), the phone doesn't sound for its notifications: they show here. Calls still ring.">
    <Toggle key="quietPhoneAtMac" title="Keep the phone quiet while I'm at this computer" />
  </SettingsGroup>
  {#if mac}
    <SettingsGroup title="Do Not Disturb on the phone" footer="To follow it here, pick shortcuts that turn this computer's Focus on and off.">
      <Shortcut key="dndOnShortcut" title="Run a shortcut when it turns on" />
      <Shortcut key="dndOffShortcut" title="Run a shortcut when it turns off" />
    </SettingsGroup>
  {/if}
</SettingsPane>
