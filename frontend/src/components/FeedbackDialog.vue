<script setup lang="ts">
// Header → Feedback: a note about the current page, saved in the user's UI usage log next to the
// navigation that led to it, to be read and actioned later.
import { computed, nextTick, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import Dialog from 'picocrank/vue/components/Dialog.vue'
import { showNotificationPopup } from 'picocrank/vue/composables/useNotificationPopups.js'
import { useUiUsageTracking } from '../composables/useUiUsageTracking'

/** The server's limit (uiusage.MaxTextLength, in bytes): it cuts longer notes. */
const MAX_LENGTH = 4000

const open = defineModel<boolean>('open', { default: false })

const route = useRoute()
const tracking = useUiUsageTracking()

const text = ref('')
const saving = ref(false)
const textarea = ref<HTMLTextAreaElement | null>(null)
const canSave = computed(() => text.value.trim() !== '' && !saving.value)

watch(open, async (isOpen) => {
  if (!isOpen) return
  await nextTick()
  textarea.value?.focus()
})

async function save() {
  if (!canSave.value) return
  saving.value = true
  try {
    const saved = await tracking.recordFeedback(text.value)
    if (saved) {
      text.value = ''
      open.value = false
      showNotificationPopup({ message: 'Feedback saved to your UI usage log', class: 'good' })
    } else {
      showNotificationPopup({ message: 'Feedback is saved in the UI usage log: turn on tracking to record it', class: 'bad' })
    }
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open" title="Record feedback" size="small" class="feedback-dialog">
    <form class="feedback-form" @submit.prevent="save">
      <label for="feedback-text">
        What would make this better? It is saved with this page (<code>{{ route.fullPath }}</code>) and your recent navigation.
      </label>
      <textarea
        id="feedback-text"
        ref="textarea"
        v-model="text"
        rows="6"
        :maxlength="MAX_LENGTH"
        placeholder="e.g. After saving an edit I want to go back to the table, not the row."
        @keydown.ctrl.enter.prevent="save"
        @keydown.meta.enter.prevent="save"
      />
    </form>
    <template #actions>
      <button type="button" class="good" :disabled="!canSave" @click="save">
        {{ saving ? 'Saving…' : 'Save feedback' }}
      </button>
      <button type="button" class="neutral" @click="open = false">Cancel</button>
    </template>
  </Dialog>
</template>

<style scoped>
.feedback-form {
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
}

.feedback-form textarea {
  /* Femtocrank pads textareas without border-box, so 100% would overflow the dialog. */
  box-sizing: border-box;
  width: 100%;
  max-width: 100%;
  min-width: 0;
  resize: vertical;
}

/* A long page path wraps rather than widening the dialog. */
.feedback-form code {
  overflow-wrap: anywhere;
}
</style>
