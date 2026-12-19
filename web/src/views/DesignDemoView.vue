<script setup lang="ts">
import { ArrowLeft, Columns2, Eye, EyeOff, LayoutDashboard, Layers, LogIn, Moon, Palette, PanelRight, Rows3, Sun } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { navigateTo, route } from '../router'
import DemoFrost from './demo/DemoFrost.vue'
import DemoLinear from './demo/DemoLinear.vue'
import DemoObsidian from './demo/DemoObsidian.vue'
import DemoSubscriptionsRedesign, { type SubsLayoutMode } from './demo/DemoSubscriptionsRedesign.vue'
import DemoTransfersRedesign, { type TransfersLayoutMode } from './demo/DemoTransfersRedesign.vue'

type SchemeId = 'subscriptions' | 'transfers' | 'obsidian' | 'linear' | 'frost'

const schemes: Array<{ id: SchemeId; num: string; name: string; tag: string; defaultMode: 'dark' | 'light' }> = [
  { id: 'subscriptions', num: 'NEW', name: '追更订阅重构', tag: 'Subscriptions Redesign', defaultMode: 'light' },
  { id: 'transfers', num: '04', name: '分享转存重构', tag: 'Transfers Workbench', defaultMode: 'light' },
  { id: 'frost', num: '03', name: 'NAS 毛玻璃', tag: 'NAS Frost', defaultMode: 'light' },
  { id: 'obsidian', num: '01', name: '影院黑金', tag: 'Cinema Obsidian', defaultMode: 'dark' },
  { id: 'linear', num: '02', name: '极客霓虹', tag: 'Linear Precision', defaultMode: 'dark' },
]

const activeScheme = computed<SchemeId>(() => {
  if (
    route.sub === 'subscriptions' ||
    route.sub === 'transfers' ||
    route.sub === 'obsidian' ||
    route.sub === 'linear' ||
    route.sub === 'frost'
  ) {
    return route.sub
  }
  return 'subscriptions'
})

const subsLayout = ref<SubsLayoutMode>(route.query.layout === 'b' ? 'b' : 'a')
const transfersLayout = ref<TransfersLayoutMode>(route.query.layout === 'b' ? 'b' : 'a')
const viewMode = ref<'login' | 'console'>(route.query.view === 'console' ? 'console' : 'login')
const colorMode = ref<'dark' | 'light'>(
  route.query.mode === 'light'
    ? 'light'
    : route.query.mode === 'dark'
      ? 'dark'
      : activeScheme.value === 'frost' || activeScheme.value === 'transfers' || activeScheme.value === 'subscriptions'
        ? 'light'
        : 'dark',
)
const barCollapsed = ref(false)
const userPinnedMode = ref(Boolean(route.query.mode))

watch(activeScheme, next => {
  if (!userPinnedMode.value) {
    colorMode.value = next === 'frost' || next === 'transfers' || next === 'subscriptions' ? 'light' : 'dark'
  }
})

function selectScheme(id: SchemeId) {
  navigateTo('demo', id, {
    view: id === 'transfers' || id === 'subscriptions' ? undefined : viewMode.value,
    layout: id === 'subscriptions' ? subsLayout.value : id === 'transfers' ? transfersLayout.value : undefined,
    mode: userPinnedMode.value ? colorMode.value : undefined,
  })
}

function setSubsLayout(l: SubsLayoutMode) {
  subsLayout.value = l
  navigateTo('demo', 'subscriptions', { layout: l, mode: userPinnedMode.value ? colorMode.value : undefined })
}

function setTransfersLayout(l: TransfersLayoutMode) {
  transfersLayout.value = l
  navigateTo('demo', 'transfers', { layout: l, mode: userPinnedMode.value ? colorMode.value : undefined })
}

function setView(v: 'login' | 'console') {
  viewMode.value = v
  navigateTo('demo', activeScheme.value, { view: v, mode: userPinnedMode.value ? colorMode.value : undefined })
}

function toggleColor() {
  userPinnedMode.value = true
  colorMode.value = colorMode.value === 'dark' ? 'light' : 'dark'
}
</script>

<template>
  <div class="demo-host">
    <!-- Floating Switcher Bar -->
    <header v-if="!barCollapsed" class="demo-bar" role="region" aria-label="视觉方案切换栏">
      <div class="demo-bar-left">
        <span class="demo-badge"><Palette :size="13" /> UI 方案对比</span>
        <div class="demo-seg">
          <button
            v-for="s in schemes"
            :key="s.id"
            type="button"
            class="demo-seg-btn"
            :class="{ active: activeScheme === s.id }"
            @click="selectScheme(s.id)"
          >
            <em class="mono">{{ s.num }}</em>
            <span>{{ s.name }}</span>
          </button>
        </div>
      </div>

      <div class="demo-bar-right">
        <div v-if="activeScheme === 'subscriptions'" class="demo-seg compact">
          <button
            type="button"
            class="demo-seg-btn"
            :class="{ active: subsLayout === 'a' }"
            @click="setSubsLayout('a')"
          >
            <Layers :size="13" /> 方案 A · 双层平衡栏
          </button>
          <button
            type="button"
            class="demo-seg-btn"
            :class="{ active: subsLayout === 'b' }"
            @click="setSubsLayout('b')"
          >
            <Rows3 :size="13" /> 方案 B · 单行统一混排
          </button>
        </div>
        <div v-else-if="activeScheme === 'transfers'" class="demo-seg compact">
          <button
            type="button"
            class="demo-seg-btn"
            :class="{ active: transfersLayout === 'a' }"
            @click="setTransfersLayout('a')"
          >
            <PanelRight :size="13" /> 方案 A · 抽屉
          </button>
          <button
            type="button"
            class="demo-seg-btn"
            :class="{ active: transfersLayout === 'b' }"
            @click="setTransfersLayout('b')"
          >
            <Columns2 :size="13" /> 方案 B · 分栏
          </button>
        </div>
        <div v-else class="demo-seg compact">
          <button
            type="button"
            class="demo-seg-btn"
            :class="{ active: viewMode === 'login' }"
            @click="setView('login')"
          >
            <LogIn :size="13" /> 登录页
          </button>
          <button
            type="button"
            class="demo-seg-btn"
            :class="{ active: viewMode === 'console' }"
            @click="setView('console')"
          >
            <LayoutDashboard :size="13" /> 工作台
          </button>
        </div>

        <button type="button" class="demo-btn" @click="toggleColor">
          <Sun v-if="colorMode === 'dark'" :size="14" />
          <Moon v-else :size="14" />
          <span>{{ colorMode === 'dark' ? '深色' : '浅色' }}</span>
        </button>

        <button type="button" class="demo-btn" title="隐藏顶部切换栏以全屏欣赏" @click="barCollapsed = true">
          <EyeOff :size="14" />
        </button>

        <button type="button" class="demo-btn exit" @click="navigateTo('dashboard')">
          <ArrowLeft :size="13" /> 返回控制台
        </button>
      </div>
    </header>

    <!-- Minimized Restore Pill -->
    <button
      v-else
      type="button"
      class="demo-restore-fab"
      @click="barCollapsed = false"
    >
      <Eye :size="14" /> 展开方案切换栏（当前：{{ schemes.find(s => s.id === activeScheme)?.name }}）
    </button>

    <!-- Full-Bleed Design Canvas -->
    <DemoSubscriptionsRedesign
      v-if="activeScheme === 'subscriptions'"
      :layout="subsLayout"
      :mode="colorMode"
      @update:layout="setSubsLayout"
    />
    <DemoTransfersRedesign
      v-else-if="activeScheme === 'transfers'"
      :layout="transfersLayout"
      :mode="colorMode"
      @update:layout="setTransfersLayout"
    />
    <DemoObsidian v-else-if="activeScheme === 'obsidian'" :view="viewMode" :mode="colorMode" @switch-view="setView" />
    <DemoLinear v-else-if="activeScheme === 'linear'" :view="viewMode" :mode="colorMode" @switch-view="setView" />
    <DemoFrost v-else :view="viewMode" :mode="colorMode" @switch-view="setView" />
  </div>
</template>

<style scoped>
.demo-host {
  min-height: 100vh;
  position: relative;
}

.demo-bar {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  z-index: 200;
  min-height: 54px;
  padding: 8px 16px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  background: rgba(10, 12, 18, 0.86);
  backdrop-filter: blur(18px);
  border-bottom: 1px solid rgba(255, 255, 255, 0.14);
  color: #f8fafc;
}

.demo-bar-left,
.demo-bar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.demo-badge {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 10px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.1);
  font-size: 12px;
  font-weight: 700;
  white-space: nowrap;
}

.demo-seg {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 3px;
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.08);
  border: 1px solid rgba(255, 255, 255, 0.1);
}

.demo-seg-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 11px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: #cbd5e1;
  font-size: 12.5px;
  font-weight: 600;
  white-space: nowrap;
}

.demo-seg-btn em {
  font-style: normal;
  font-size: 10.5px;
  opacity: 0.72;
}

.demo-seg-btn:hover {
  color: #ffffff;
  background: rgba(255, 255, 255, 0.08);
}

.demo-seg-btn.active {
  background: #ffffff;
  color: #09090b;
}

.demo-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 34px;
  padding: 0 11px;
  border-radius: 8px;
  border: 1px solid rgba(255, 255, 255, 0.16);
  background: rgba(255, 255, 255, 0.08);
  color: #f8fafc;
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
}

.demo-btn:hover {
  background: rgba(255, 255, 255, 0.16);
}

.demo-btn.exit {
  border-color: rgba(52, 211, 153, 0.4);
  background: rgba(52, 211, 153, 0.14);
  color: #6ee7b7;
}

.demo-restore-fab {
  position: fixed;
  right: 18px;
  bottom: 18px;
  z-index: 200;
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 38px;
  padding: 0 14px;
  border-radius: 999px;
  border: 1px solid rgba(255, 255, 255, 0.22);
  background: rgba(10, 12, 18, 0.88);
  backdrop-filter: blur(14px);
  color: #ffffff;
  font-size: 12.5px;
  font-weight: 600;
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.45);
}
</style>
