<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Switch, Stepper, toast } from '@goobkit/ui'
  import Toggle from '../parts/Toggle.svelte'
  import { System } from '@wailsio/runtime'
  import { settings, setSetting, launchAtLogin } from '../lib/settings.svelte.js'

  const mac = System.IsMac()
  let atLogin = $state(false)
  launchAtLogin.get().then((v) => (atLogin = v)).catch(() => {})

  async function setAtLogin(on) {
    try {
      await launchAtLogin.set(on)
    } catch {
      atLogin = !on
      toast("Couldn't change this setting", { tone: 'error' })
    }
  }
</script>

<SettingsPane title="General">
  <SettingsGroup
    title={mac ? 'Menu bar' : 'Tray'}
    footer="Without the icon, closing the window quits the app."
  >
    <SettingsRow title={mac ? 'Show in the menu bar' : 'Show in the tray'}>
      <Switch checked={settings.tray} onchange={(on) => setSetting('tray', on)} />
    </SettingsRow>
    {#if mac}
      <SettingsRow title="Show in the Dock" description="Off: GoobLink lives in the menu bar, and is in the Dock only while its window is open.">
        <Switch checked={settings.dock} disabled={!settings.tray} onchange={(on) => setSetting('dock', on)} />
      </SettingsRow>
      <SettingsRow title="Phone's battery in the icon" description="The phone in the icon fills with its battery level, with a bolt inside while it charges; struck through while the phone is away.">
        <Switch checked={settings.trayBattery} disabled={!settings.tray} onchange={(on) => setSetting('trayBattery', on)} />
      </SettingsRow>
    {/if}
  </SettingsGroup>

  <SettingsGroup title={mac ? 'Buttons in the menu bar panel' : 'Buttons'} footer="Each shows as a round button; hover over one for its name.">
    <Toggle key="menuRing" title="Ring the phone" />
    <Toggle key="menuDND" title="Do Not Disturb on the phone" />
    <Toggle key="menuLock" title="Lock the phone" />
    <Toggle key="menuFiles" title="Send files" />
    <Toggle key="menuScreen" title="The phone's screen in a window" disabled={!settings.mirror} description={settings.mirror ? '' : 'Turn on "Show the phone in a window" in Screen first.'} />
    <Toggle key="menuCamera" title="The phone's camera in a window" disabled={!settings.mirror} />
    <Toggle key="menuScreenshot" title="Screenshot of the phone" description="Needs root on the phone." />
    {#if mac}<Toggle key="menuHotspot" title="The phone's hotspot" description="Gets this computer online through the phone: it joins the phone's own network until pressed again. Needs root on the phone." />{/if}
    <Toggle key="menuMusic" title="What's playing" />
  </SettingsGroup>

  {#if mac}
    <SettingsGroup title="Touch Bar"
      footer="With GoobBar running, GoobLink's plugin shows the phone's notifications (with a quick reply and the app's buttons), login codes to copy, calls, files crossing and the offer to carry on the phone's music here. What it shows and for how long is set in GoobBar's settings, under GoobLink.">
      <Toggle key="touchBar" title="Show on the Touch Bar" />
    </SettingsGroup>
  {/if}

  <SettingsGroup title="Other apps"
    footer="GoobMessages' call button runs GoobLink --dial; the phone shows its dialler and the call starts there.">
    <Toggle key="allowDial" title="Let other apps start a call on the phone" />
  </SettingsGroup>

  <SettingsGroup title="Phone battery">
    <Toggle key="lowBatteryAlert" title="Warn when the phone's battery is low" />
    <SettingsRow title="Warn at">
      <Stepper value={settings.lowBatteryLevel} min={5} max={50} step={5} unit="%" disabled={!settings.lowBatteryAlert}
        onchange={(v) => setSetting('lowBatteryLevel', v)} />
    </SettingsRow>
  </SettingsGroup>

  <SettingsGroup title="Startup">
    <SettingsRow title="Open at login">
      <Switch bind:checked={atLogin} onchange={setAtLogin} />
    </SettingsRow>
  </SettingsGroup>
</SettingsPane>
