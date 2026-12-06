<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Picker, Notice } from '@goobkit/ui'
  import Toggle from '../parts/Toggle.svelte'
  import { settings, setSetting } from '../lib/settings.svelte.js'
  import { view } from '../lib/link.svelte.js'

  const choices = $derived([{ value: '', label: 'Whatever plays' }, ...(view.sources ?? []).map((s) => ({ value: s.id, label: s.name }))])
</script>

<SettingsPane title="Media">
  <SettingsGroup title="The phone's music">
    <Toggle key="showPhoneMedia" title="Show what the phone plays" />
  </SettingsGroup>

  <SettingsGroup title="This computer's music"
    footer="Players that are media sources (GoobMusic, and others that implement the Goob media source contract) show on the phone and can be controlled from it.">
    {#if view.mediaProblem}
      <Notice tone="warning">{view.mediaProblem}</Notice>
    {/if}
    <Toggle key="sendMacMedia" title="Show it on the phone" />
    <Toggle key="phoneControlsMac" title="Let the phone control it" disabled={!settings.sendMacMedia} />
    <SettingsRow title="Player shown">
      <Picker value={settings.macMediaSource} options={choices} onchange={(v) => setSetting('macMediaSource', v)} />
    </SettingsRow>
  </SettingsGroup>

  <SettingsGroup title="Moving music"
    footer="Carries on with the same song, from the same place, on the other device. Music moves to this computer into a player that takes it (GoobMusic looks the songs up in its library).">
    <Toggle key="handoff" title="Move music between the phone and this computer" />
    <Toggle key="sleepSnapshot" title="Let the phone carry on while this computer sleeps" description="The phone is told what plays here before this computer sleeps or the two part." disabled={!settings.handoff} />
  </SettingsGroup>
</SettingsPane>
