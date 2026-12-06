<!-- The phone's battery: one-colour icon and the level. -->
<script>
  import BatteryIcon from '@lucide/svelte/icons/battery'
  import BatteryLow from '@lucide/svelte/icons/battery-low'
  import BatteryCharging from '@lucide/svelte/icons/battery-charging'
  let { level, charging = false } = $props()
  const Icon = $derived(charging ? BatteryCharging : level <= 20 ? BatteryLow : BatteryIcon)
</script>

<span class="battery" title={charging ? 'Charging' : 'Battery'}>
  <Icon size={14} strokeWidth={2} aria-hidden="true" />{level}%
</span>

<style>
  .battery { display: inline-flex; align-items: center; gap: 3px; font-variant-numeric: tabular-nums; }
</style>
