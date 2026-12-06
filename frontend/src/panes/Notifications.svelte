<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Switch, Button } from '@goobkit/ui'
  import { System } from '@wailsio/runtime'
  import Toggle from '../parts/Toggle.svelte'
  import Shortcut from '../parts/Shortcut.svelte'
  import { settings, setSetting } from '../lib/settings.svelte.js'
  import { view, Link } from '../lib/link.svelte.js'

  const mac = System.IsMac()
  const off = $derived(!settings.mirrorNotifs)
  function allow(pkg, on) {
    const blocked = new Set(settings.blocked ?? [])
    on ? blocked.delete(pkg) : blocked.add(pkg)
    setSetting('blocked', [...blocked])
  }
</script>

<SettingsPane title="Notifications">
  <SettingsGroup>
    <Toggle key="mirrorNotifs" title="Show the phone's notifications here" />
  </SettingsGroup>

  <SettingsGroup title="Showing them">
    <Toggle key="notifSound" title="Play a sound" disabled={off} />
    <Toggle key="hideContent" title="Hide what they say" description="Shows only the app's name in banners." disabled={off} />
    <Toggle key="skipSilent" title="Leave out silent notifications" disabled={off} />
    <Toggle key="quietWhenPhoneDND" title="No sound while the phone is in Do Not Disturb" disabled={off} />
    <Toggle key="showCodes" title="Offer to copy login codes" disabled={off} />
    <Toggle key="clickOpensOnPhone" title="Clicking one opens it on the phone" disabled={off} />
    <Toggle key="syncDismiss" title="Remove them here when they go on the phone" disabled={off} />
  </SettingsGroup>

  {#if mac}
    <SettingsGroup title="The same message twice"
      footer="When an app on this computer already shows the message (the same chat app on both), the phone's copy isn't shown. Reading other apps' banners needs the Accessibility permission.">
      <Toggle key="skipMacCopies" title="Skip notifications this computer already shows" disabled={off} />
      {#if settings.skipMacCopies && !view.bannersOK}
        <SettingsRow title="Accessibility permission" description="Not granted yet.">
          <Button size="sm" onclick={() => Link.AskBanners()}>Allow…</Button>
        </SettingsRow>
      {/if}
    </SettingsGroup>
  {/if}

  <SettingsGroup title="Calls">
    <Toggle key="callAlerts" title="Show incoming calls" />
    <Toggle key="pauseForCalls" title="Pause music here during a call" />
    {#if mac}
      <Shortcut key="callStartShortcut" title="Run a shortcut when a call starts" />
      <Shortcut key="callEndShortcut" title="Run a shortcut when it ends" />
    {/if}
  </SettingsGroup>

  <SettingsGroup title="To the phone"
    footer="Lets scripts on this computer show a notification on the phone: GoobLink notify &lt;title&gt; [text]. The phone app shows them once it is updated for it; until then they are ignored.">
    <Toggle key="notifyPhone" title="Allow notifications from this computer on the phone" />
  </SettingsGroup>

  {#if view.apps?.length}
    <SettingsGroup title="Apps" footer="Apps switched off here don't send their notifications at all.">
      {#each view.apps as a (a.pkg)}
        <SettingsRow title={a.name}>
          <Switch checked={!(settings.blocked ?? []).includes(a.pkg)} disabled={off} onchange={(on) => allow(a.pkg, on)} />
        </SettingsRow>
      {/each}
    </SettingsGroup>
  {/if}
</SettingsPane>
