<script setup lang="ts">
import Icon from './Icon.vue'
import type { Instance } from '../types'

defineProps<{ instances: Instance[]; selectedId: string; player: string; appVersion: string }>()

const emit = defineEmits<{
  (e: 'select', id: string): void
  (e: 'new'): void
  (e: 'nav', page: string): void
}>()
</script>

<template>
  <aside class="sidebar">
    <div class="brand">
      <div class="brand-logo" aria-hidden="true">
        <img src="../assets/logo.png" alt="" />
      </div>
      <div class="brand-text">
        <strong>MC-Launcher</strong>
        <small>离线单机启动器</small>
      </div>
      <span class="brand-version">{{ appVersion }}</span>
    </div>

    <div class="side-section">
      <div class="section-label">实例 <span>{{ instances.length }}</span></div>
      <div class="instance-list">
        <button
          v-for="inst in instances"
          :key="inst.id"
          type="button"
          class="inst"
          :class="{ 'is-active': inst.id === selectedId }"
          :aria-current="inst.id === selectedId ? 'true' : 'false'"
          @click="emit('select', inst.id)"
        >
          <span class="inst-icon">
            <svg v-if="inst.icon === 'grass'" viewBox="0 0 32 32">
              <rect width="32" height="32" fill="#1b241c" />
              <rect y="16" width="32" height="16" fill="#6b4a2f" />
              <rect y="13" width="32" height="6" fill="#7cc45a" />
              <rect x="6" y="20" width="4" height="4" fill="#7a5638" />
              <rect x="21" y="23" width="5" height="4" fill="#5a3d27" />
            </svg>
            <svg v-else-if="inst.icon === 'sky'" viewBox="0 0 32 32">
              <rect width="32" height="32" fill="#1d2f3a" />
              <rect y="20" width="32" height="12" fill="#3b4a3e" />
              <rect x="5" y="8" width="12" height="5" fill="#dfe8df" opacity="0.18" />
              <rect x="18" y="6" width="9" height="4" fill="#dfe8df" opacity="0.12" />
              <rect x="6" y="21" width="20" height="3" fill="#77aec9" opacity="0.5" />
            </svg>
            <svg v-else viewBox="0 0 32 32">
              <rect width="32" height="32" fill="#20211f" />
              <rect y="18" width="32" height="14" fill="#3a3b38" />
              <rect x="5" y="9" width="9" height="7" fill="#4b4c48" />
              <rect x="18" y="5" width="7" height="7" fill="#3a3b38" />
              <rect x="16" y="20" width="6" height="4" fill="#d8ad5a" opacity="0.55" />
            </svg>
          </span>
          <span class="inst-main">
            <span class="inst-name">{{ inst.name }}</span>
            <span class="inst-meta">{{ inst.version }} · Java {{ inst.java }}</span>
          </span>
          <span class="inst-side">
            <span class="inst-dot" :class="inst.status"></span>
            <span class="inst-state">{{ inst.status === 'ready' ? '就绪' : '待下载' }}</span>
          </span>
        </button>
      </div>
      <button type="button" class="new-instance" @click="emit('new')">
        <Icon name="plus" :size="14" />
        <span>新建实例</span>
      </button>
    </div>

    <div class="side-section">
      <div class="section-label">资料库</div>
      <nav class="side-nav" aria-label="资料库">
        <button type="button" class="nav-btn" @click="emit('nav', 'saves')">
          <Icon name="box" /><span>存档</span>
        </button>
        <button type="button" class="nav-btn" @click="emit('nav', 'logs')">
          <Icon name="terminal" /><span>日志</span>
        </button>
        <button type="button" class="nav-btn" @click="emit('nav', 'settings')">
          <Icon name="settings" /><span>设置</span>
        </button>
      </nav>
    </div>

    <div class="player-card">
      <div class="avatar" aria-hidden="true">
        <svg viewBox="0 0 32 32">
          <rect width="32" height="32" fill="#2a211b" />
          <rect x="6" y="3" width="20" height="8" fill="#3a2a1e" />
          <rect x="4" y="10" width="24" height="13" fill="#c99b74" />
          <rect x="4" y="23" width="24" height="9" fill="#3d6f9e" />
          <rect x="9" y="15" width="4" height="3" fill="#1c2a3a" />
          <rect x="19" y="15" width="4" height="3" fill="#1c2a3a" />
          <rect x="14" y="20" width="4" height="2" fill="#8a5a44" />
        </svg>
      </div>
      <div class="player-main">
        <div class="player-name">{{ player }}</div>
        <div class="player-sub">离线模式 · 5627dd98…</div>
      </div>
      <span class="player-badge">离线</span>
    </div>
    <div class="side-foot">{{ appVersion }} · 本地实例 · 离线模式</div>
  </aside>
</template>
