<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Save, Rocket, FileCode } from 'lucide-vue-next'
import { apiFetch } from '../api'
import PageSkeleton from '../components/PageSkeleton.vue'

interface StackFile {
  path: string
  content: string
}

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const route = useRoute()
const router = useRouter()

const stackName = computed(() => String(route.params.name || ''))
const ready = ref(false)
const files = ref<StackFile[]>([])
const activePath = ref('docker-compose.yml')
const saving = ref(false)

const activeFile = computed(() => files.value.find(f => f.path === activePath.value) || null)

async function load() {
  ready.value = false
  try {
    const res = await apiFetch<{ files: StackFile[] }>(`/api/stacks/${encodeURIComponent(stackName.value)}/files`)
    files.value = res.files || []
    if (files.value.length > 0 && !files.value.some(f => f.path === activePath.value)) {
      activePath.value = files.value[0].path
    }
  } catch (e: any) {
    emit('toast', e.message || '加载环境栈文件失败', 'err')
    router.replace('/stacks')
    return
  } finally {
    ready.value = true
  }
}

onMounted(load)

async function save(applyNow: boolean) {
  saving.value = true
  try {
    await apiFetch(`/api/stacks/${encodeURIComponent(stackName.value)}/files`, {
      method: 'PUT',
      body: JSON.stringify({ files: files.value }),
    })
    if (applyNow) {
      emit('toast', `${stackName.value} 配置已保存，正在构建并拉起生效`)
      router.push({ path: '/stacks', query: { run: stackName.value, op: 'up' } })
    } else {
      emit('toast', `${stackName.value} 全部配置文件已保存`)
      router.push('/stacks')
    }
  } catch (e: any) {
    emit('toast', e.message || '保存失败', 'err')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
        @click="router.push('/stacks')"
      >
        <ArrowLeft class="h-3.5 w-3.5" /> 返回环境工坊
      </button>
      <div class="font-mono text-xs text-slate-500">环境栈：{{ stackName }}（共 {{ files.length }} 个配置文件）</div>
    </div>

    <PageSkeleton v-if="!ready" variant="settings" />

    <div v-else class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 px-5 py-3.5">
        <div class="flex flex-wrap items-center gap-2">
          <div class="mr-2 flex items-center gap-1.5 text-sm font-semibold text-slate-900">
            <FileCode class="h-4 w-4 text-slate-700" />
            <span class="font-mono">{{ stackName }}</span>
          </div>
          <div class="flex flex-wrap gap-1 rounded-lg border border-slate-200 bg-slate-50 p-0.5 text-xs">
            <button
              v-for="f in files"
              :key="f.path"
              class="rounded-md px-2.5 py-1 font-mono transition"
              :class="activePath === f.path ? 'bg-slate-900 text-white' : 'text-slate-600 hover:text-slate-900'"
              @click="activePath = f.path"
            >
              {{ f.path }}
            </button>
          </div>
        </div>
        <span class="text-[11px] text-slate-400">支持直接修改 Compose、.env、Dockerfile 与运行配置</span>
      </div>

      <div class="bg-slate-950 p-5">
        <textarea
          v-if="activeFile"
          v-model="activeFile.content"
          spellcheck="false"
          class="min-h-[58vh] w-full resize-y bg-transparent font-mono text-xs leading-relaxed focus:outline-none"
          :class="activeFile.path === '.env' ? 'text-amber-200' : 'text-emerald-300'"
        />
      </div>

      <div class="flex flex-wrap items-center justify-between gap-3 border-t border-slate-200 bg-slate-50 px-5 py-3.5">
        <button
          type="button"
          class="rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-700 hover:bg-slate-100"
          @click="router.push('/stacks')"
        >
          取消
        </button>
        <div class="flex items-center gap-2">
          <button
            type="button"
            :disabled="saving"
            class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-800 hover:bg-slate-100 disabled:opacity-50"
            @click="save(false)"
          >
            <Save class="h-3.5 w-3.5" /> {{ saving ? '保存中...' : '保存全部文件' }}
          </button>
          <button
            type="button"
            :disabled="saving"
            class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
            @click="save(true)"
          >
            <Rocket class="h-3.5 w-3.5" /> 保存并重新构建拉起
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
