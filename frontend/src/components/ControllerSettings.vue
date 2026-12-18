<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import * as Launcher from '../../bindings/mc-launcher/uiapp/wails/launcherservice'
import type { ControllerInfo, ControllerModStatus } from '../../bindings/mc-launcher/uiapp/wails/models'

const props = defineProps<{ instanceId: string }>()
const emit = defineEmits<{ saved: [] }>()

const controllers = ref<ControllerInfo[]>([])
const actions = ref<string[]>([])
const inputs = ref<string[]>([])
const bindings = reactive<Record<string, string>>({})
const device = ref('')
const modStatus = ref<ControllerModStatus | null>(null)
const loading = ref(true)
const saving = ref(false)
const exporting = ref(false)
const error = ref('')
const exportedPath = ref('')

const actionLabels: Record<string, string> = {
  attack: '攻击 / 破坏', use: '使用 / 放置', jump: '跳跃', sneak: '潜行', sprint: '疾跑',
  forward: '前进', back: '后退', left: '左移', right: '右移', inventory: '物品栏',
  drop: '丢弃物品', pause: '暂停', pickItem: '选取方块',
  hotbar1: '快捷栏 1', hotbar2: '快捷栏 2', hotbar3: '快捷栏 3',
  hotbar4: '快捷栏 4', hotbar5: '快捷栏 5', hotbar6: '快捷栏 6',
  hotbar7: '快捷栏 7', hotbar8: '快捷栏 8', hotbar9: '快捷栏 9',
  lookUp: '视角向上', lookDown: '视角向下', lookLeft: '视角向左', lookRight: '视角向右',
}

function readError(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [devices, options, profile, status] = await Promise.all([
      Launcher.ListControllers(),
      Launcher.ControllerOptions(),
      Launcher.InstanceControllerProfile(props.instanceId),
      Launcher.ControllerModStatus(props.instanceId),
    ])
    controllers.value = devices || []
    actions.value = options.actions || []
    inputs.value = options.inputs || []
    modStatus.value = status
    for (const action of actions.value) bindings[action] = profile.bindings?.[action] || ''
    device.value = profile.device || controllers.value[0]?.name || ''
  } catch (err) {
    error.value = readError(err)
  } finally {
    loading.value = false
  }
}

async function refresh() {
  try {
    controllers.value = (await Launcher.ListControllers()) || []
    if (!device.value && controllers.value[0]) device.value = controllers.value[0].name
  } catch (err) {
    error.value = readError(err)
  }
}

async function save() {
  saving.value = true
  error.value = ''
  try {
    await Launcher.SaveInstanceControllerProfile(props.instanceId, { device: device.value, bindings: { ...bindings } })
    emit('saved')
  } catch (err) {
    error.value = readError(err)
  } finally {
    saving.value = false
  }
}

async function exportProfile() {
  exporting.value = true
  error.value = ''
  try {
    exportedPath.value = await Launcher.ExportControllerProfile(props.instanceId)
    emit('saved')
  } catch (err) {
    error.value = readError(err)
  } finally {
    exporting.value = false
  }
}

onMounted(load)
</script>

<template>
  <div v-if="error" class="error-box" role="alert">{{ error }}</div>
  <div v-if="loading" class="empty">正在读取手柄与 Mod 状态…</div>

  <template v-else>
    <div class="device-head">
      <div>
        <h3>已识别手柄</h3>
        <p>通过 macOS system_profiler 读取 USB / 蓝牙设备；实际输入由 Minecraft 手柄 Mod 处理。</p>
      </div>
      <button type="button" class="btn btn-sm" @click="refresh">重新检测</button>
    </div>
    <div v-if="controllers.length" class="device-list">
      <button
        v-for="item in controllers"
        :key="item.name"
        type="button"
        class="device-card"
        :class="{ 'is-active': device === item.name }"
        @click="device = item.name"
      >
        <b>{{ item.name }}</b>
        <span>{{ item.transport }}<template v-if="item.battery"> · 电量 {{ item.battery }}</template></span>
      </button>
    </div>
    <div v-else class="empty">没有识别到手柄。请连接 Xbox / PlayStation / Switch 手柄后重新检测。</div>

    <div class="mod-box" :class="modStatus?.ready ? 'is-ok' : 'is-warn'">
      <b>{{ modStatus?.ready ? '手柄 Mod 已就绪' : '尚未满足手柄 Mod 条件' }}</b>
      <span>
        加载器：{{ modStatus?.loader || '未知' }} · 手柄 Mod：{{ modStatus?.controllerMod || '未检测到' }}
      </span>
      <small v-if="!modStatus?.ready">
        需要 Fabric + MidnightControls 或 Controllable。原版 Minecraft Java 不接收手柄输入；本启动器不会做系统级键鼠注入。
      </small>
      <small v-else>绑定配置可导出给 Mod 使用；游戏运行时不能写入。</small>
    </div>

    <h3 class="bind-title">绑定</h3>
    <p class="bind-hint">选择每个动作对应的手柄输入。当前为配置编辑器，不在此页实时捕获手柄事件。</p>
    <div class="bind-grid">
      <label v-for="action in actions" :key="action" class="bind-row">
        <span>{{ actionLabels[action] || action }}</span>
        <select v-model="bindings[action]">
          <option value="">未绑定</option>
          <option v-for="input in inputs" :key="input" :value="input">{{ input }}</option>
        </select>
      </label>
    </div>
    <div class="bind-actions">
      <span v-if="exportedPath" class="mono export-path">已导出：{{ exportedPath }}</span>
      <button type="button" class="btn btn-sm" :disabled="exporting" @click="exportProfile">{{ exporting ? '导出中…' : '导出配置' }}</button>
      <button type="button" class="btn btn-sm btn-primary" :disabled="saving" @click="save">{{ saving ? '保存中…' : '保存绑定' }}</button>
    </div>
  </template>
</template>

<style scoped>
.device-head { display: flex; justify-content: space-between; gap: 12px; align-items: flex-start; }
.device-head h3, .bind-title { margin: 0; font-size: 12px; }
.device-head p, .bind-hint { margin: 4px 0 10px; color: var(--muted); font-size: 10px; line-height: 1.55; }
.device-list { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 8px; }
.device-card { display: grid; gap: 4px; padding: 9px 10px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface-2); text-align: left; }
.device-card b { font-size: 10.5px; color: var(--text); }
.device-card span { color: var(--muted); font-size: 9.5px; }
.device-card.is-active { border-color: var(--accent); background: rgba(124,196,90,.06); }
.mod-box { display: grid; gap: 4px; margin: 14px 0; padding: 10px 11px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface-2); font-size: 10px; color: var(--text-2); }
.mod-box.is-ok { border-color: rgba(124,196,90,.3); }
.mod-box.is-warn { border-color: rgba(216,173,90,.35); }
.mod-box b { font-size: 11px; }
.mod-box small { color: var(--muted); line-height: 1.55; }
.bind-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 7px 12px; }
.bind-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; font-size: 10.5px; color: var(--text-2); }
.bind-row select { width: 145px; padding: 6px 8px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface-2); color: var(--text); font: inherit; }
.bind-actions { display: flex; align-items: center; justify-content: flex-end; gap: 7px; margin-top: 14px; }
.export-path { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin-right: auto; color: var(--faint); font-size: 9px; }
.error-box { margin-bottom: 10px; padding: 9px 11px; border: 1px solid rgba(216,115,103,.35); border-radius: 8px; background: rgba(216,115,103,.07); font-size: 10.5px; }
.empty { padding: 30px 0; text-align: center; color: var(--muted); font-size: 10.5px; }
@media (max-width: 760px) { .bind-grid { grid-template-columns: 1fr; } .bind-row select { width: 55%; } .bind-actions { flex-wrap: wrap; } }
</style>
