<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Save, FileCode } from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch } from '../api'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const route = useRoute()
const router = useRouter()

const filePath = computed(() => String(route.query.path || ''))
const parentDir = computed(() => {
  const parts = filePath.value.split('/')
  parts.pop()
  return parts.join('/') || 'www'
})

const content = ref('')
const ready = ref(false)
const saving = ref(false)

onMounted(async () => {
  if (!filePath.value) {
    router.replace('/files')
    return
  }
  try {
    const res = await apiFetch<{ content: string }>(`/api/files/content?path=${encodeURIComponent(filePath.value)}`)
    content.value = res.content
  } catch (e: any) {
    emit('toast', e.message || '读取文件失败', 'err')
    router.replace({ path: '/files', query: { path: parentDir.value } })
    return
  } finally {
    ready.value = true
  }
})

async function save() {
  saving.value = true
  try {
    await apiFetch('/api/files/content', {
      method: 'PUT',
      body: JSON.stringify({ path: filePath.value, content: content.value }),
    })
    emit('toast', `已保存 ${filePath.value}`)
  } catch (e: any) {
    emit('toast', e.message || '保存失败', 'err')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="space-y-4">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
        @click="router.push({ path: '/files', query: { path: parentDir } })"
      >
        <ArrowLeft class="h-3.5 w-3.5" /> 返回目录 ({{ parentDir }})
      </button>
      <button
        :disabled="saving || !ready"
        class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
        @click="save"
      >
        <Save class="h-3.5 w-3.5" /> {{ saving ? '保存中...' : '保存文件 (Ctrl+S)' }}
      </button>
    </div>

    <PageSkeleton v-if="!ready" variant="settings" />

    <div v-else class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="flex items-center gap-2 border-b border-slate-200 px-5 py-3">
        <FileCode class="h-4 w-4 text-slate-600" />
        <span class="font-mono text-xs font-semibold text-slate-900">{{ filePath }}</span>
      </div>
      <div class="bg-slate-950 p-5">
        <textarea
          v-model="content"
          spellcheck="false"
          class="min-h-[64vh] w-full resize-y bg-transparent font-mono text-xs leading-relaxed text-slate-100 focus:outline-none"
          @keydown.ctrl.s.prevent="save"
          @keydown.meta.s.prevent="save"
        />
      </div>
    </div>
  </div>
</template>
