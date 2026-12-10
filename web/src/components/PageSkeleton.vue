<script setup lang="ts">
defineProps<{
  variant: 'overview' | 'list' | 'deploy' | 'cards' | 'containers' | 'table' | 'settings'
  rows?: number
}>()
</script>

<template>
  <!-- OVERVIEW -->
  <div v-if="variant === 'overview'" class="space-y-6" aria-busy="true" aria-label="加载中">
    <div class="grid grid-cols-2 gap-3.5 lg:grid-cols-4">
      <div v-for="i in 4" :key="i" class="rounded-2xl border border-slate-200/80 bg-white p-4">
        <div class="flex items-center justify-between">
          <div class="sk h-3 w-20 rounded" />
          <div class="sk h-4 w-4 rounded" />
        </div>
        <div class="mt-3 flex items-baseline gap-2">
          <div class="sk h-7 w-12 rounded-md" />
          <div class="sk h-3 w-16 rounded" />
        </div>
      </div>
    </div>

    <div class="grid grid-cols-1 gap-5 lg:grid-cols-3">
      <div class="rounded-2xl border border-slate-200/80 bg-white p-5">
        <div class="mb-4 flex items-center justify-between">
          <div class="sk h-4 w-28 rounded" />
          <div class="sk h-5 w-5 rounded" />
        </div>
        <div class="space-y-2.5">
          <div v-for="i in 3" :key="i" class="flex items-center justify-between rounded-xl bg-slate-50 px-3 py-2.5">
            <div class="sk h-3 w-16 rounded" />
            <div class="sk h-3 w-24 rounded" />
          </div>
        </div>
      </div>

      <div class="rounded-2xl border border-slate-200/80 bg-white p-5 lg:col-span-2">
        <div class="sk mb-4 h-4 w-24 rounded" />
        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div v-for="i in 4" :key="i" class="rounded-xl border border-slate-100 p-3.5">
            <div class="sk h-3.5 w-24 rounded" />
            <div class="sk mt-2 h-3 w-full rounded" />
            <div class="sk mt-1.5 h-3 w-2/3 rounded" />
          </div>
        </div>
      </div>
    </div>

    <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="flex items-center justify-between border-b border-slate-100 px-5 py-3.5">
        <div class="sk h-4 w-24 rounded" />
        <div class="sk h-3 w-14 rounded" />
      </div>
      <div class="divide-y divide-slate-100">
        <div v-for="i in 5" :key="i" class="flex items-center justify-between gap-4 px-5 py-3">
          <div class="flex items-center gap-2.5">
            <div class="sk h-4 w-8 rounded" />
            <div class="sk h-3.5 w-24 rounded" />
            <div class="sk h-3.5 w-32 rounded" />
          </div>
          <div class="sk h-3 w-28 rounded" />
        </div>
      </div>
    </div>
  </div>

  <!-- SITE LIST -->
  <div v-else-if="variant === 'list'" class="space-y-5" aria-busy="true" aria-label="加载中">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex items-center gap-2">
        <div class="sk h-9 w-60 rounded-xl" />
        <div class="sk h-9 w-48 rounded-xl" />
      </div>
      <div class="flex items-center gap-2">
        <div class="sk h-9 w-28 rounded-xl" />
        <div class="sk h-9 w-24 rounded-xl" />
      </div>
    </div>

    <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="divide-y divide-slate-100">
        <div v-for="i in (rows || 4)" :key="i" class="flex flex-col justify-between gap-4 px-5 py-4 sm:flex-row sm:items-center">
          <div class="flex-1 space-y-2.5">
            <div class="flex items-center gap-2">
              <div class="sk h-5 w-14 rounded-md" />
              <div class="sk h-4 w-32 rounded" />
              <div class="sk h-5 w-20 rounded-md" />
              <div class="sk h-5 w-20 rounded-md" />
            </div>
            <div class="flex items-center gap-3">
              <div class="sk h-3 w-28 rounded" />
              <div class="sk h-3 w-44 rounded" />
            </div>
          </div>
          <div class="flex items-center gap-2">
            <div class="sk mr-1 h-5 w-9 rounded-full" />
            <div class="sk h-7 w-7 rounded-lg" />
            <div class="sk h-7 w-7 rounded-lg" />
            <div class="sk h-7 w-7 rounded-lg" />
            <div class="sk h-7 w-7 rounded-lg" />
          </div>
        </div>
      </div>
    </div>
  </div>

  <!-- DEPLOY -->
  <div v-else-if="variant === 'deploy'" class="space-y-6" aria-busy="true" aria-label="加载中">
    <div class="flex items-center justify-between gap-4 rounded-2xl border border-slate-200/80 bg-white px-5 py-4">
      <div class="flex items-center gap-3">
        <div class="sk h-9 w-9 rounded-xl" />
        <div class="space-y-1.5">
          <div class="sk h-4 w-48 rounded" />
          <div class="sk h-3 w-72 rounded" />
        </div>
      </div>
      <div class="sk h-8 w-28 rounded-xl" />
    </div>

    <div class="flex items-center justify-between">
      <div class="sk h-4 w-32 rounded" />
      <div class="flex items-center gap-2">
        <div class="sk h-9 w-20 rounded-xl" />
        <div class="sk h-9 w-28 rounded-xl" />
      </div>
    </div>

    <div class="grid grid-cols-1 gap-4">
      <div v-for="i in (rows || 3)" :key="i" class="rounded-2xl border border-slate-200/80 bg-white p-5">
        <div class="flex items-center justify-between gap-4">
          <div class="space-y-2">
            <div class="flex items-center gap-2">
              <div class="sk h-4 w-36 rounded" />
              <div class="sk h-5 w-16 rounded-full" />
              <div class="sk h-5 w-14 rounded-full" />
            </div>
            <div class="sk h-3 w-64 rounded" />
          </div>
          <div class="flex items-center gap-2">
            <div class="sk h-8 w-20 rounded-lg" />
            <div class="sk h-8 w-8 rounded-lg" />
            <div class="sk h-8 w-8 rounded-lg" />
          </div>
        </div>
      </div>
    </div>
  </div>

  <!-- STACK CARDS -->
  <div v-else-if="variant === 'cards'" class="space-y-5" aria-busy="true" aria-label="加载中">
    <div class="flex items-center justify-between">
      <div class="sk h-4 w-40 rounded" />
      <div class="flex items-center gap-2">
        <div class="sk h-9 w-20 rounded-xl" />
        <div class="sk h-9 w-28 rounded-xl" />
      </div>
    </div>

    <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <div v-for="i in (rows || 2)" :key="i" class="rounded-2xl border border-slate-200/80 bg-white p-5">
        <div class="flex items-start justify-between">
          <div class="space-y-1.5">
            <div class="sk h-4 w-28 rounded" />
            <div class="sk h-3 w-52 rounded" />
          </div>
          <div class="sk h-5 w-20 rounded-full" />
        </div>
        <div class="mt-4 space-y-2">
          <div v-for="j in 3" :key="j" class="flex items-center justify-between rounded-lg bg-slate-50 px-3 py-2">
            <div class="sk h-3 w-36 rounded" />
            <div class="sk h-3 w-16 rounded" />
          </div>
        </div>
        <div class="mt-4 flex items-center justify-between border-t border-slate-100 pt-3.5">
          <div class="flex items-center gap-2">
            <div class="sk h-7 w-20 rounded-lg" />
            <div class="sk h-7 w-20 rounded-lg" />
            <div class="sk h-7 w-14 rounded-lg" />
          </div>
          <div class="flex items-center gap-1.5">
            <div class="sk h-7 w-7 rounded-lg" />
            <div class="sk h-7 w-7 rounded-lg" />
          </div>
        </div>
      </div>
    </div>
  </div>

  <!-- CONTAINERS & RUNTIMES -->
  <div v-else-if="variant === 'containers'" class="space-y-6" aria-busy="true" aria-label="加载中">
    <div class="space-y-3">
      <div class="flex items-center justify-between">
        <div class="sk h-4 w-36 rounded" />
        <div class="sk h-8 w-16 rounded-xl" />
      </div>
      <div class="grid grid-cols-1 gap-4 md:grid-cols-3">
        <div v-for="i in 3" :key="i" class="rounded-2xl border border-slate-200/80 bg-white p-5">
          <div class="flex items-center justify-between">
            <div class="sk h-4 w-28 rounded" />
            <div class="sk h-5 w-14 rounded-full" />
          </div>
          <div class="mt-4 space-y-2">
            <div class="flex justify-between"><div class="sk h-3 w-12 rounded" /><div class="sk h-3 w-24 rounded" /></div>
            <div class="flex justify-between"><div class="sk h-3 w-12 rounded" /><div class="sk h-3 w-28 rounded" /></div>
            <div class="flex justify-between"><div class="sk h-3 w-16 rounded" /><div class="sk h-3 w-16 rounded" /></div>
          </div>
          <div class="sk mt-4 h-9 w-full rounded-xl" />
        </div>
      </div>
    </div>

    <div class="space-y-3">
      <div class="flex items-center justify-between">
        <div class="sk h-4 w-40 rounded" />
        <div class="flex items-center gap-2">
          <div class="sk h-8 w-48 rounded-xl" />
          <div class="sk h-8 w-36 rounded-xl" />
        </div>
      </div>
      <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
        <div class="border-b border-slate-100 bg-slate-50/70 px-5 py-3">
          <div class="sk h-3 w-full max-w-md rounded" />
        </div>
        <div class="divide-y divide-slate-100">
          <div v-for="i in 5" :key="i" class="grid grid-cols-5 gap-4 px-5 py-3.5">
            <div class="sk h-3.5 w-32 rounded" />
            <div class="sk h-3.5 w-28 rounded" />
            <div class="sk h-3.5 w-20 rounded" />
            <div class="sk h-3.5 w-24 rounded" />
            <div class="sk h-4 w-16 rounded" />
          </div>
        </div>
      </div>
    </div>
  </div>

  <!-- TABLE (CERTS / AUDIT) -->
  <div v-else-if="variant === 'table'" class="space-y-5" aria-busy="true" aria-label="加载中">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex items-center gap-2">
        <div class="sk h-9 w-60 rounded-xl" />
        <div class="sk h-9 w-36 rounded-xl" />
      </div>
      <div class="sk h-9 w-24 rounded-xl" />
    </div>

    <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="border-b border-slate-100 bg-slate-50/70 px-5 py-3">
        <div class="sk h-3 w-full max-w-lg rounded" />
      </div>
      <div class="divide-y divide-slate-100">
        <div v-for="i in (rows || 6)" :key="i" class="grid grid-cols-5 gap-4 px-5 py-3.5">
          <div class="sk h-3.5 w-28 rounded" />
          <div class="sk h-3.5 w-24 rounded" />
          <div class="sk h-4 w-14 rounded" />
          <div class="sk h-3.5 w-36 rounded" />
          <div class="sk h-3.5 w-20 rounded" />
        </div>
      </div>
    </div>
  </div>

  <!-- SETTINGS FORM -->
  <div v-else class="space-y-5" aria-busy="true" aria-label="加载中">
    <div class="rounded-2xl border border-slate-200/80 bg-white p-6">
      <div class="sk h-4 w-36 rounded" />
      <div class="sk mt-2 h-3 w-72 rounded" />
      <div class="mt-5 grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div class="rounded-xl border border-slate-100 p-4">
          <div class="sk h-4 w-28 rounded" />
          <div class="sk mt-2 h-3 w-full rounded" />
          <div class="sk mt-1.5 h-3 w-3/4 rounded" />
        </div>
        <div class="rounded-xl border border-slate-100 p-4">
          <div class="sk h-4 w-28 rounded" />
          <div class="sk mt-2 h-3 w-full rounded" />
          <div class="sk mt-1.5 h-3 w-3/4 rounded" />
        </div>
      </div>
      <div class="mt-5 space-y-2 border-t border-slate-100 pt-5">
        <div class="sk h-3 w-40 rounded" />
        <div class="sk h-9 w-full max-w-md rounded-xl" />
      </div>
      <div class="sk mt-5 h-9 w-28 rounded-xl" />
    </div>
  </div>
</template>
