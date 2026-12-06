<script setup lang="ts">
// The user's own UI usage tracking: turn it on or off, see how much is logged, and download or
// clear the log (a JSONL file kept on the server, readable by its owner). A second, separate opt-in
// lets administrators include the log in the activity log bundle; the bundle holds it only while
// both are on.
import { computed, onMounted, ref } from 'vue'
import { HugeiconsIcon } from '@hugeicons/vue'
import { Analytics01Icon, Delete01Icon, Download01Icon } from '@hugeicons/core-free-icons'
import Section from 'picocrank/vue/components/Section.vue'
import FormLayout from 'picocrank/vue/components/FormLayout.vue'
import FormField from 'picocrank/vue/components/FormField.vue'
import RadioGroup from 'picocrank/vue/components/RadioGroup.vue'
import NotificationBlock from 'picocrank/vue/components/NotificationBlock.vue'
import { createApiClient } from '../stores/api'
import { downloadAuthenticated } from '../utils/download'
import { useUiUsageTracking } from '../composables/useUiUsageTracking'

const client = createApiClient()
const tracking = useUiUsageTracking()

const loading = ref(true)
const saving = ref(false)
const error = ref('')
const enabled = ref(false)
const sharing = ref(false)
const lineCount = ref(0)
const maxLines = ref(1000)

const summary = computed(() => lineCount.value === 0
  ? 'Nothing is logged yet.'
  : `${lineCount.value} of at most ${maxLines.value} lines logged; the oldest are dropped as new ones arrive.`)

async function load() {
  error.value = ''
  try {
    await tracking.flush()
    const res = await client.getUIUsageSettings({})
    enabled.value = res.trackingEnabled
    sharing.value = res.bundleSharingEnabled
    lineCount.value = res.lineCount
    maxLines.value = res.maxLines || 1000
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    loading.value = false
  }
}

async function setEnabled(on: boolean) {
  saving.value = true
  error.value = ''
  try {
    const res = await client.setUIUsageTracking({ enabled: on })
    enabled.value = res.trackingEnabled
    tracking.setTrackingEnabled(res.trackingEnabled)
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    saving.value = false
  }
}

async function setSharing(on: boolean) {
  saving.value = true
  error.value = ''
  try {
    const res = await client.setUIUsageBundleSharing({ enabled: on })
    sharing.value = res.bundleSharingEnabled
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    saving.value = false
  }
}

async function download() {
  error.value = ''
  try {
    await tracking.flush()
    await downloadAuthenticated('/api/ui-usage.jsonl', 'sickrock-ui-usage.jsonl')
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
}

async function clearLog() {
  if (!confirm('Delete your UI usage log? This cannot be undone.')) return
  error.value = ''
  try {
    await client.clearUIUsageLog({})
    lineCount.value = 0
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
}

onMounted(load)
</script>

<template>
  <Section title="UI usage" subtitle="Your own record of how you move around SickRock." :icon="Analytics01Icon">
    <template #toolbar>
      <button type="button" class="inline-icon neutral" :disabled="loading" @click="download">
        <HugeiconsIcon :icon="Download01Icon" width="1em" height="1em" aria-hidden="true" />
        <span>Download log</span>
      </button>
      <button type="button" class="inline-icon bad" :disabled="loading || lineCount === 0" @click="clearLog">
        <HugeiconsIcon :icon="Delete01Icon" width="1em" height="1em" aria-hidden="true" />
        <span>Clear log</span>
      </button>
    </template>

    <p v-if="loading" class="subtle">Loading…</p>
    <FormLayout v-else @submit.prevent>
      <FormField
        label="Track and log UI usage"
        component-has-label
        description="Records the pages you open and the sidebar and header links and buttons you click, with the time and app version, to help find navigation loops, hot spots and things to improve. Nothing you type is recorded, except notes you save with the header's Record feedback button, which are kept with the page you were on. The log is kept on the server, and only you can download it unless you also choose to share it below."
      >
        <RadioGroup
          :model-value="enabled"
          name="ui-usage-tracking"
          variant="boolean"
          aria-label="Track and log UI usage"
          :disabled="saving"
          :options="[
            { value: true, label: 'Yes' },
            { value: false, label: 'No' },
          ]"
          @update:model-value="setEnabled"
        />
      </FormField>
      <FormField
        label="Share with administrators"
        component-has-label
        description="Lets administrators include your log, under your user id rather than your name, in the activity log bundle they download to find things to fix and improve. Off unless you turn it on; it only applies while tracking is on, and turning it off leaves your log out of later bundles."
      >
        <RadioGroup
          :model-value="sharing"
          name="ui-usage-bundle-sharing"
          variant="boolean"
          aria-label="Share with administrators"
          :disabled="saving || !enabled"
          :options="[
            { value: true, label: 'Yes' },
            { value: false, label: 'No' },
          ]"
          @update:model-value="setSharing"
        />
      </FormField>
      <FormField label="Log" component-has-label :description="summary">
        <code>sickrock-ui-usage.jsonl</code>
      </FormField>
    </FormLayout>

    <NotificationBlock v-if="error" type="error" :message="error" />
  </Section>
</template>
