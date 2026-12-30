<template>
  <section class="history">
    <div class="filters">
      <strong>{{ $t('ui.ipTraffic') }}</strong>
      <Btn sm :variant="period === 'month' ? 'primary' : 'subtle'" @click="period='month'">{{ $t('ui.ipMonth') }}</Btn>
      <Btn sm :variant="period === 'previous' ? 'primary' : 'subtle'" @click="period='previous'">{{ $t('ui.ipPrevious') }}</Btn>
      <input type="date" :aria-label="$t('ui.ipDay')" :value="period.includes('-') ? period : ''" @change="pickDay">
    </div>
    <p v-if="loading">{{ $t('loading') }}</p>
    <p v-else-if="!report">{{ $t('ui.ipError') }}</p>
    <p v-else-if="!report.enabled">{{ $t('ui.ipOff') }}</p>
    <template v-else>
      <p>{{ $t('ui.ipHelp') }}</p>
      <p v-if="report.partial" role="status" class="warning">{{ $t('ui.ipPartial') }} {{ report.missing?.join(', ') }}</p>
      <p v-if="!report.rows.length">{{ $t('ui.ipEmpty') }}</p>
      <div v-else class="scroll">
        <table>
          <thead>
            <tr><th>IP · {{ $t('ui.sessNode') }}</th><th>↑ {{ $t('stats.upload') }}</th><th>↓ {{ $t('stats.download') }}</th><th>{{ $t('ui.sessUsage') }}</th></tr>
          </thead>
          <tbody class="mono">
            <tr v-for="row in report.rows" :key="row.node + '/' + row.ip">
              <td><span dir="ltr">{{ row.ip }}</span><small>{{ row.node || $t('ui.sessLocal') }}</small></td>
              <td dir="ltr">{{ size(row.up) }}</td><td dir="ltr">{{ size(row.down) }}</td><td dir="ltr"><b>{{ size(row.up + row.down) }}</b></td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
  </section>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import Btn from '@/components/ui/Btn.vue'
import HttpUtils from '@/plugins/httputil'

type Report = {
  enabled: boolean
  rows: { node: string; ip: string; up: number; down: number }[]
  partial: boolean
  missing?: string[]
}
const props = defineProps<{ name: string; refresh: number }>()
const period = ref('month')
const loading = ref(false)
const report = ref<Report>()
const pickDay = (e: Event) => { period.value = (e.target as HTMLInputElement).value || 'month' }
const size = (n: number) => {
  if (n < 1000) return n + ' B'
  if (n < 1e6) return (n / 1000).toFixed(2) + ' KB'
  if (n < 1e9) return (n / 1e6).toFixed(2) + ' MB'
  return (n / 1e9).toFixed(2) + ' GB'
}

watch([() => props.name, () => props.refresh, period], async ([name, , range], _, onCleanup) => {
  let current = true
  onCleanup(() => { current = false })
  report.value = undefined
  loading.value = true
  try {
    const res = await HttpUtils.get('api/sourceTraffic', { name, period: range })
    if (current && res.success) report.value = res.obj
  } catch {
    // An unavailable node or panel must never look like zero usage.
  } finally {
    if (current) loading.value = false
  }
}, { immediate: true })
</script>

<style scoped>
.history { margin-top: 16px; border-top: 1px solid var(--line); padding-top: 14px; }
.filters { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; }
.filters strong { margin-inline-end: auto; }
input { color: inherit; background: var(--surface-3); border: 1px solid var(--line-2); padding: 5px; border-radius: 6px; }
p, small { display: block; color: var(--text-3); font-size: 12px; margin: 6px 0; }
.warning { color: var(--text); font-weight: 600; }
.scroll { max-height: 38vh; overflow: auto; }
table { border-collapse: collapse; width: 100%; font-size: 12px; }
td,th { padding: 9px 6px; text-align: end; white-space: nowrap; border-bottom: 1px solid var(--line-2); }
td:first-child,th:first-child { text-align: start; }
th { position: sticky; top: 0; background: var(--surface-3); }
small { margin: 2px 0 0; }
</style>
