<script>
  import { SettingsPane, SettingsGroup } from '@goobkit/ui'
  import Toggle from '../parts/Toggle.svelte'
  import { settings } from '../lib/settings.svelte.js'
</script>

<SettingsPane title="Clipboard">
  <SettingsGroup footer="Passwords copied in a password manager, and copied files, stay on this computer. A copy made while the phone is away goes when it comes back, unless something newer was copied on the phone.">
    <Toggle key="clipToPhone" title="Send what is copied here to the phone" />
    <Toggle key="clipFromPhone" title="Take what is copied on the phone" />
    <Toggle key="clipImages" title="Pictures too" disabled={!settings.clipToPhone && !settings.clipFromPhone} />
  </SettingsGroup>
</SettingsPane>
